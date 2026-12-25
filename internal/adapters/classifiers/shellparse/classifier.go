package shellparse

import (
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	literalOnlyChars = "\\*?[]{}~#"
	maxListFile      = 256 << 10
)

type IgnoredFiles interface {
	Ignored(path string, effort *domain.Effort) domain.IgnoreFinding
	Walk(folder string, effort *domain.Effort, visit domain.FolderVisit) (whole bool)
}

type OpenIgnoredFiles func(home, configHome string, roots []string) IgnoredFiles

type Classifier struct {
	env         map[string]string
	openIgnored OpenIgnoredFiles
}

var _ ports.Classifier = Classifier{}

func New() Classifier {
	return Classifier{}
}

func ForEnv(environ []string, openIgnored OpenIgnoredFiles) Classifier {
	env := make(map[string]string, len(environ))
	for _, kv := range environ {
		if name, value, ok := strings.Cut(kv, "="); ok {
			env[name] = value
		}
	}
	return Classifier{env: env, openIgnored: openIgnored}
}

func (c Classifier) Classify(effort *domain.Effort, script domain.Script, sessionRoot string) domain.Classification {
	command := script.Text
	if !effort.Spend(1 + len(command)/bytesPerStep) {
		return domain.Classification{Unreadable: true}
	}
	file, err := parse(command)
	if err != nil {
		return domain.Classification{Unreadable: true}
	}
	links := contain.NewResolver()
	out := domain.Classification{Hints: hints(links, file, sessionRoot), RealPath: links.RealPath, IsFolder: contain.IsFolder, Exists: contain.Exists, ReadText: readText}
	home, homeSet := c.home()
	w := newWalker(effort, script, filepath.Clean(sessionRoot), home, homeSet)
	w.wholeTemps = domain.UnsplitTempPlace(c.env["TMPDIR"])
	for _, args := range script.Given.Of(effort, domain.PositionalValues) {
		w.names(domain.PositionalValues, args)
	}
	w.walk(file)
	out.Unreadable, out.TooDeep = w.garbled, w.tooDeep
	out.Calls, out.Writes = w.calls, w.writes
	out.Gives, out.GivenNames, out.Ways = w.valued || script.Given != nil, w.named, w.ways
	if real, ok := links.RealPath(filepath.Clean(sessionRoot)); ok {
		out.RealRoot = real
	}
	if c.openIgnored != nil {
		files := c.openIgnored(home, c.env["XDG_CONFIG_HOME"], []string{filepath.Clean(sessionRoot), out.RealRoot})
		out.Ignored, out.WalkFolder = files.Ignored, files.Walk
	}
	out.Expand = expandPattern
	words, shape := simpleWords(command, file)
	switch {
	case shape == plainCommand && !script.AfterCd:
		out.Simple = true
		out.Words = words
		out.PathTrap = pathTrap(words[0], os.Getenv("PATH"), sessionRoot, c.userHome)
	case shape == quotedCommand:
		out.QuotedWord = true
	}
	return out
}

func readText(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxListFile {
		return "", false
	}
	text, err := os.ReadFile(path)
	return string(text), err == nil
}

func (c Classifier) userHome(name string) (string, bool) {
	if name == "" && c.env != nil {
		if home, ok := c.env["HOME"]; ok {
			return home, true
		}
		return accountHome(user.Current())
	}
	return UserHome(name)
}

func (c Classifier) home() (string, bool) {
	if c.env == nil {
		return os.LookupEnv("HOME")
	}
	home, ok := c.env["HOME"]
	return home, ok
}

func parse(command string) (*syntax.File, error) {
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash), syntax.KeepComments(true))
	file, err := parser.Parse(strings.NewReader(command), "")
	if err != nil {
		return nil, err
	}
	syntax.Walk(file, func(n syntax.Node) bool {
		if s, ok := n.(*syntax.Stmt); ok {
			endAtBody(s)
		}
		return true
	})
	return file, nil
}

func endAtBody(s *syntax.Stmt) {
	declared, ok := s.Cmd.(*syntax.FuncDecl)
	if !ok || declared.Body == nil {
		return
	}
	list, ok := declared.Body.Cmd.(*syntax.BinaryCmd)
	if !ok {
		return
	}
	first := list
	for {
		inner, ok := first.X.Cmd.(*syntax.BinaryCmd)
		if !ok {
			break
		}
		first = inner
	}
	own := *declared
	own.Body = first.X
	first.X = &syntax.Stmt{Position: s.Position, Cmd: &own}
	s.Cmd = list
}

type commandShape int

const (
	otherCommand commandShape = iota
	plainCommand
	quotedCommand
)

func simpleWords(command string, file *syntax.File) ([]string, commandShape) {
	if strings.ContainsAny(command, "\n\r") || len(file.Stmts) != 1 || len(file.Last) != 0 {
		return nil, otherCommand
	}
	stmt := file.Stmts[0]
	if len(stmt.Comments) != 0 || stmt.Semicolon.IsValid() || stmt.Negated || stmt.Background || stmt.Coprocess || stmt.Disown || len(stmt.Redirs) != 0 {
		return nil, otherCommand
	}
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) != 0 || len(call.Args) == 0 {
		return nil, otherCommand
	}
	words := make([]string, 0, len(call.Args))
	shape := plainCommand
	for _, w := range call.Args {
		text, ok := plainLiteral(w)
		switch {
		case ok:
			words = append(words, text)
		case quotedLiteral(w):
			shape = quotedCommand
		default:
			return nil, otherCommand
		}
	}
	if shape != plainCommand {
		return nil, shape
	}
	return words, shape
}

func quotedLiteral(w *syntax.Word) bool {
	quoted := false
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			literal, escaped := escapedLiteral(p.Value)
			if !literal {
				return false
			}
			quoted = quoted || escaped
		case *syntax.SglQuoted:
			if p.Dollar {
				return false
			}
			quoted = true
		case *syntax.DblQuoted:
			if p.Dollar || slices.ContainsFunc(p.Parts, func(inner syntax.WordPart) bool { _, lit := inner.(*syntax.Lit); return !lit }) {
				return false
			}
			quoted = true
		default:
			return false
		}
	}
	return quoted
}

func escapedLiteral(text string) (literal, escaped bool) {
	for i := 0; i < len(text); i++ {
		switch {
		case text[i] == '\\' && i+1 < len(text) && text[i+1] != '\n':
			i++
			escaped = true
		case strings.IndexByte(literalOnlyChars, text[i]) >= 0:
			return false, false
		}
	}
	return true, escaped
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

func hints(links *contain.Resolver, file *syntax.File, root string) []domain.Hint {
	found := map[domain.Hint]bool{}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.CallExpr:
			words := wordTexts(n.Args)
			for _, h := range callHints(links, words, root) {
				found[h] = true
			}
		case *syntax.Redirect:
			if writesFile(n) {
				if target, ok := wordText(n.Word); ok && outside(links, target, root) {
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

func writesFile(r *syntax.Redirect) bool {
	switch r.Op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrInOut, syntax.RdrClob, syntax.AppClob, syntax.RdrAll, syntax.RdrAllClob, syntax.AppAll, syntax.AppAllClob:
		return r.Word != nil
	case syntax.DplOut:
		return r.Word != nil && !namesDescriptor(r.Word)
	}
	return false
}

func namesDescriptor(w *syntax.Word) bool {
	target, literal := wordText(w)
	return literal && strings.Trim(strings.TrimSuffix(target, "-"), "0123456789") == ""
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
	wrappers       = []string{"sudo", "doas", "pkexec", "run0", "command", "builtin", "exec", "nohup", "time", "env", "nice", "xargs", "arch", "noglob", "nocorrect", "-"}
	networkFirst   = []string{"curl", "wget", "ssh", "scp", "sftp", "ftp", "rsync", "nc", "ncat", "netcat", "telnet", "socat", "http", "https", "aria2c"}
	networkSecond  = map[string][]string{"git": {"push", "fetch", "pull", "clone", "ls-remote", "submodule"}, "npm": {"install", "i", "ci", "add", "update", "publish"}, "pnpm": {"install", "i", "add", "update", "publish"}, "yarn": {"install", "add", "upgrade", "publish"}, "pip": {"install", "download"}, "pip3": {"install", "download"}, "go": {"get", "install"}, "cargo": {"install", "fetch", "publish"}, "brew": {"install", "upgrade", "update"}, "apt": {"install", "update", "upgrade"}, "apt-get": {"install", "update", "upgrade"}, "docker": {"pull", "push", "login"}, "gem": {"install"}, "bundle": {"install"}, "uv": {"pip", "add", "sync"}}
	deleteFirst    = []string{"rm", "rmdir", "unlink", "shred"}
	writeFirst     = []string{"cp", "mv", "tee", "touch", "mkdir", "ln", "link", "install"}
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

func callHints(links *contain.Resolver, words []string, root string) []domain.Hint {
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
			if w != "" && !strings.HasPrefix(w, "-") && outside(links, w, root) {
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

func outside(links *contain.Resolver, target, root string) bool {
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
		return root == "" || !inside(links, root, clean)
	}
	if root == "" {
		return strings.HasPrefix(filepath.Clean(target), "..")
	}
	return !inside(links, root, filepath.Join(root, target))
}

func inside(links *contain.Resolver, root, path string) bool {
	reached := path
	if real, ok := links.RealPath(path); ok {
		reached = real
	}
	roots := []string{root}
	if real, ok := links.RealPath(root); ok {
		roots = append(roots, real)
	}
	return slices.ContainsFunc(roots, func(r string) bool { return contain.Within(r, reached) })
}
