package shellparse

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const literalOnlyChars = "\\*?[]{}~#"

type Classifier struct {
	env map[string]string
}

var _ ports.Classifier = Classifier{}

func New() Classifier {
	return Classifier{}
}

func ForEnv(environ []string) Classifier {
	env := make(map[string]string, len(environ))
	for _, kv := range environ {
		if name, value, ok := strings.Cut(kv, "="); ok {
			env[name] = value
		}
	}
	return Classifier{env: env}
}

func (c Classifier) Classify(script domain.Script, sessionRoot string) domain.Classification {
	command := script.Text
	file, err := parse(command)
	if err != nil {
		return domain.Classification{Unreadable: true}
	}
	out := domain.Classification{Hints: hints(file, sessionRoot), Calls: calls(file)}
	e := newExpander(file, sessionRoot, os.Getenv("HOME"), c.lookup, positional(script))
	out.Paths, out.DeletesOutside, out.Unclear, out.UnclearWord = paths(command, file, e, sessionRoot)
	if words, ok := simpleWords(command, file); ok {
		out.Simple = true
		out.Words = words
		out.PathTrap = pathTrap(words[0], os.Getenv("PATH"), sessionRoot)
	}
	return out
}

func (c Classifier) lookup(name string) (string, bool) {
	if c.env == nil {
		return os.LookupEnv(name)
	}
	if shellSets(name) {
		return "", false
	}
	return c.env[name], true
}

func positional(script domain.Script) []string {
	if script.ArgsUnknown {
		return nil
	}
	return append([]string{}, script.Args...)
}

func parse(command string) (*syntax.File, error) {
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash), syntax.KeepComments(true))
	return parser.Parse(strings.NewReader(command), "")
}

func simpleWords(command string, file *syntax.File) ([]string, bool) {
	if strings.ContainsAny(command, "\n\r") || len(file.Stmts) != 1 || len(file.Last) != 0 {
		return nil, false
	}
	stmt := file.Stmts[0]
	if len(stmt.Comments) != 0 || stmt.Semicolon.IsValid() || stmt.Negated || stmt.Background || stmt.Coprocess || stmt.Disown || len(stmt.Redirs) != 0 {
		return nil, false
	}
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) != 0 || len(call.Args) == 0 {
		return nil, false
	}
	words := make([]string, 0, len(call.Args))
	for _, w := range call.Args {
		text, ok := plainLiteral(w)
		if !ok {
			return nil, false
		}
		words = append(words, text)
	}
	return words, true
}

func calls(file *syntax.File) [][]string {
	var out [][]string
	syntax.Walk(file, func(node syntax.Node) bool {
		if call, ok := node.(*syntax.CallExpr); ok && len(call.Args) > 0 {
			out = append(out, wordTexts(call.Args))
		}
		return true
	})
	return out
}

func plainLiteral(w *syntax.Word) (string, bool) {
	if w == nil || len(w.Parts) != 1 {
		return "", false
	}
	lit, ok := w.Parts[0].(*syntax.Lit)
	if !ok || lit.Value == "" || strings.ContainsAny(lit.Value, literalOnlyChars) || !domain.PlainWord(lit.Value) {
		return "", false
	}
	return lit.Value, true
}

func hints(file *syntax.File, root string) []domain.Hint {
	found := map[domain.Hint]bool{}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.CallExpr:
			words := wordTexts(n.Args)
			for _, h := range callHints(words, root) {
				found[h] = true
			}
		case *syntax.Redirect:
			if writesTo(n.Op) {
				if target, ok := wordText(n.Word); ok && outside(target, root) {
					found[domain.HintWritesOutside] = true
				}
			}
		}
		return true
	})
	var out []domain.Hint
	for _, h := range []domain.Hint{domain.HintNetwork, domain.HintDeletes, domain.HintWritesOutside, domain.HintProjectCode} {
		if found[h] {
			out = append(out, h)
		}
	}
	return out
}

func writesTo(op syntax.RedirOperator) bool {
	switch op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrInOut, syntax.RdrClob, syntax.AppClob, syntax.RdrAll, syntax.RdrAllClob, syntax.AppAll, syntax.AppAllClob:
		return true
	}
	return false
}

func wordTexts(args []*syntax.Word) []string {
	out := make([]string, len(args))
	for i, w := range args {
		out[i], _ = wordText(w)
	}
	return out
}

func wordText(w *syntax.Word) (string, bool) {
	if w == nil {
		return "", false
	}
	var b strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(unescape(p.Value, false))
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, inner := range p.Parts {
				lit, ok := inner.(*syntax.Lit)
				if !ok {
					return "", false
				}
				b.WriteString(unescape(lit.Value, true))
			}
		default:
			return "", false
		}
	}
	return b.String(), true
}

const escapableInDoubleQuotes = "$`\"\\\n"

func unescape(text string, quoted bool) string {
	if !strings.Contains(text, `\`) {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && i+1 < len(text) && (!quoted || strings.IndexByte(escapableInDoubleQuotes, text[i+1]) >= 0) {
			i++
			if text[i] != '\n' {
				b.WriteByte(text[i])
			}
			continue
		}
		b.WriteByte(text[i])
	}
	return b.String()
}

var (
	wrappers       = []string{"sudo", "doas", "command", "exec", "nohup", "time", "env", "nice", "xargs"}
	networkFirst   = []string{"curl", "wget", "ssh", "scp", "sftp", "ftp", "rsync", "nc", "ncat", "netcat", "telnet", "socat", "http", "https", "aria2c"}
	networkSecond  = map[string][]string{"git": {"push", "fetch", "pull", "clone", "ls-remote", "submodule"}, "npm": {"install", "i", "ci", "add", "update", "publish"}, "pnpm": {"install", "i", "add", "update", "publish"}, "yarn": {"install", "add", "upgrade", "publish"}, "pip": {"install", "download"}, "pip3": {"install", "download"}, "go": {"get", "install"}, "cargo": {"install", "fetch", "publish"}, "brew": {"install", "upgrade", "update"}, "apt": {"install", "update", "upgrade"}, "apt-get": {"install", "update", "upgrade"}, "docker": {"pull", "push", "login"}, "gem": {"install"}, "bundle": {"install"}, "uv": {"pip", "add", "sync"}}
	deleteFirst    = []string{"rm", "rmdir", "unlink", "shred"}
	writeFirst     = []string{"cp", "mv", "tee", "touch", "mkdir", "ln", "install"}
	projectFirst   = []string{"make", "gmake", "just", "pytest", "tox", "nox", "rake", "gradle", "mvn", "npx", "bun", "deno"}
	projectSecond  = map[string][]string{"npm": {"test", "run", "start", "exec", "t"}, "pnpm": {"test", "run", "start", "exec", "t"}, "yarn": {"test", "run", "start", "exec"}, "go": {"test", "run", "generate"}, "cargo": {"run", "test", "build", "bench"}, "python": {"-m"}, "python3": {"-m"}}
	devicesAllowed = []string{"/dev/null", "/dev/stdout", "/dev/stderr", "/dev/tty"}
)

func unwrapped(words []string) []string {
	for len(words) > 0 && slices.Contains(wrappers, domain.ProgramKey(words[0])) {
		words = words[1:]
		for len(words) > 0 && (strings.HasPrefix(words[0], "-") || strings.Contains(words[0], "=")) {
			words = words[1:]
		}
	}
	return words
}

func callHints(words []string, root string) []domain.Hint {
	words = unwrapped(words)
	if len(words) == 0 || words[0] == "" {
		return nil
	}
	first := domain.ProgramKey(words[0])
	second := ""
	if len(words) > 1 {
		second = words[1]
	}
	var out []domain.Hint
	if slices.Contains(networkFirst, first) || slices.Contains(networkSecond[first], second) {
		out = append(out, domain.HintNetwork)
	}
	if deletes(first, words) {
		out = append(out, domain.HintDeletes)
	}
	if slices.Contains(writeFirst, first) {
		for _, w := range words[1:] {
			if w != "" && !strings.HasPrefix(w, "-") && outside(w, root) {
				out = append(out, domain.HintWritesOutside)
				break
			}
		}
	}
	if slices.Contains(projectFirst, first) || slices.Contains(projectSecond[first], second) || strings.HasPrefix(words[0], "./") {
		out = append(out, domain.HintProjectCode)
	}
	return out
}

func paths(command string, file *syntax.File, e *expander, root string) (out []string, deletesOutside bool, word string, unclear bool) {
	add := func(w *syntax.Word) ([]string, bool) {
		found, ok := e.paths(w)
		if !ok && !unclear {
			unclear = true
			word = sourceText(command, w)
		}
		out = append(out, found...)
		return found, ok
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.CallExpr:
			args := unwrappedWords(n.Args)
			texts := wordTexts(args)
			removes := len(texts) > 0 && deletes(domain.ProgramKey(texts[0]), texts)
			for i, w := range n.Args {
				found, ok := add(w)
				if removes && i > len(n.Args)-len(args) && (!ok || anyOutside(found, root)) {
					deletesOutside = true
				}
			}
		case *syntax.Redirect:
			if readsWord(n.Op) {
				add(n.Word)
			}
		}
		return true
	})
	return out, deletesOutside, word, unclear || e.unclear
}

func sourceText(command string, node syntax.Node) string {
	start, end := int(node.Pos().Offset()), int(node.End().Offset())
	if start < 0 || end > len(command) || start >= end {
		return ""
	}
	return command[start:end]
}

func anyOutside(paths []string, root string) bool {
	realRoot, _ := realPath(filepath.Clean(root))
	return slices.ContainsFunc(paths, func(p string) bool {
		return outside(p, root) && (realRoot == "" || outside(p, realRoot))
	})
}

func readsWord(op syntax.RedirOperator) bool {
	switch op {
	case syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc, syntax.DplIn, syntax.DplOut:
		return false
	}
	return true
}

func deletes(first string, words []string) bool {
	switch {
	case slices.Contains(deleteFirst, first):
		return true
	case first == "git" && len(words) > 1 && words[1] == "clean":
		return true
	case first == "git" && len(words) > 2 && words[1] == "reset" && slices.Contains(words[2:], "--hard"):
		return true
	case first == "find" && slices.Contains(words[1:], "-delete"):
		return true
	}
	return false
}

func outside(target, root string) bool {
	if target == "" {
		return false
	}
	if strings.HasPrefix(target, "~") {
		return true
	}
	if filepath.IsAbs(target) {
		clean := filepath.Clean(target)
		if slices.Contains(devicesAllowed, clean) || strings.HasPrefix(clean, "/dev/fd/") {
			return false
		}
		return root == "" || !within(clean, root)
	}
	if root == "" {
		return strings.HasPrefix(filepath.Clean(target), "..")
	}
	return !within(filepath.Join(root, target), root)
}

func within(path, root string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
