package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type ReviewerPrompt struct {
	Name   string
	Prompt string
}

type SkippedReviewer struct {
	Name string
	Why  string
}

type reviewerRule struct {
	name      string
	always    bool
	code      bool
	paths     []*regexp.Regexp
	content   []*regexp.Regexp
	contentIn *regexp.Regexp
	topic     string
}

const AdjudicatorName = "adjudicator"

func patterns(exprs ...string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(exprs))
	for i, e := range exprs {
		out[i] = regexp.MustCompile(e)
	}
	return out
}

var (
	scriptFiles = regexp.MustCompile(`(?i)\.([mc]?[jt]sx?|json|html?|vue|svelte)$`)
	yamlFiles   = regexp.MustCompile(`(?i)\.ya?ml$`)
	docFiles    = regexp.MustCompile(`(?i)\.(md|markdown|mdx|txt|rst|adoc|asciidoc)$`)
)

var reviewerRules = []reviewerRule{
	{name: "adversarial", always: true},
	{name: "security", always: true},
	{name: "slop", code: true, topic: "code"},
	{name: "architecture", code: true, topic: "code"},
	{name: "design-pattern", code: true, topic: "code"},
	{name: "css", paths: patterns(`\.css$`, `\.s[ac]ss$`, `\.less$`), content: patterns(`<style[\s>]`, `\bstyled\.[a-z]+`+"`", `\bcss`+"`", `@emotion/`, `styled-components`), contentIn: scriptFiles, topic: "stylesheets"},
	{name: "database", paths: patterns(`(^|/)(migrations|migrate|alembic)/`, `\.sql$`, `(^|/)schema\.prisma$`, `(^|/)schema\.rb$`), content: patterns(`database/sql`, `\bsqlx\b`, `\bgorm\b`, `\bpgx\b`, `\bpsycopg`, `\bsqlalchemy\b`, `\bredis\b`, `\bRedis\b`, `\bprisma\b`, `\bknex\b`, `\bsequelize\b`, `\bmongoose\b`, `\bmysql\b`, `\bsqlite3?\b`, `\bSELECT\s+.+\s+FROM\s`, `\bINSERT\s+INTO\s`, `\bCREATE\s+TABLE\s`), topic: "database code or migrations"},
	{name: "docker", paths: patterns(`(^|/)Dockerfile$`, `(^|/)Containerfile$`, `\.Dockerfile$`, `(^|/)docker-bake\.hcl$`, `(^|/)compose[^/]*\.ya?ml$`, `(^|/)docker-compose[^/]*\.ya?ml$`), topic: "Docker builds or Compose files"},
	{name: "go", paths: patterns(`(^|/)go\.mod$`, `\.go$`), topic: "Go code"},
	{name: "kubernetes", paths: patterns(`(^|/)Chart\.yaml$`, `(^|/)kustomization\.yaml$`), content: patterns(`(?m)^apiVersion:\s`), contentIn: yamlFiles, topic: "Kubernetes manifests"},
	{name: "opentelemetry", paths: patterns(`(?i)(^|/)[^/]*(otel|opentelemetry|collector)[^/]*\.(ya?ml|json|toml)$`), content: patterns(`(?i)opentelemetry`, `\bOTEL_[A-Z_]+`, `(?i)\botlp`, `(?m)^\s*(receivers|exporters):\s*$`), topic: "OpenTelemetry setup"},
	{name: "python", paths: patterns(`(^|/)pyproject\.toml$`, `(^|/)setup\.py$`, `(^|/)requirements[^/]*\.txt$`, `\.py$`), topic: "Python code"},
	{name: "react", paths: patterns(`\.jsx$`, `\.tsx$`), content: patterns(`"react"\s*:`, `from ['"]react['"]`), contentIn: scriptFiles, topic: "React code"},
	{name: "terraform", paths: patterns(`\.tf$`, `\.tofu$`, `\.tfvars$`, `\.tftest\.hcl$`, `(^|/)terragrunt\.hcl$`), topic: "Terraform"},
	{name: "typescript", paths: patterns(`\.ts$`, `\.tsx$`, `\.mts$`, `\.cts$`, `(^|/)tsconfig[^/]*\.json$`), content: patterns(`//\s*@ts-check`, `"checkJs"`, `\.d\.ts\b`), contentIn: scriptFiles, topic: "TypeScript"},
	{name: "ui", paths: patterns(`\.html?$`, `\.css$`, `\.jsx$`, `\.tsx$`, `\.vue$`, `\.svelte$`, `\.tmpl$`, `\.jinja$`, `\.erb$`), content: patterns(`(?m)^\s*<(div|span|button|form|template|section|input)[\s>]`, `\bclassName=`), contentIn: scriptFiles, topic: "front-end code"},
	{name: "web-components", content: patterns(`customElements\.define`, `from ['"]lit['"]`, `@microsoft/fast`, `@stencil/core`, `\bLitElement\b`), contentIn: scriptFiles, topic: "custom elements"},
}

var codeExtensions = []string{
	".go", ".py", ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".mts", ".cts", ".rb", ".java", ".kt", ".kts", ".scala",
	".c", ".h", ".cc", ".cpp", ".hpp", ".cs", ".rs", ".swift", ".m", ".mm", ".php", ".pl", ".lua", ".sh", ".bash", ".zsh",
	".ex", ".exs", ".erl", ".hs", ".clj", ".dart", ".vue", ".svelte", ".sql", ".tf", ".tofu", ".r", ".jl", ".zig", ".nim",
	".groovy", ".fs", ".ml", ".elm",
}

var codeNames = []string{"Dockerfile", "Containerfile", "Makefile", "Justfile", "Rakefile", "Gemfile"}

func CheckReviewerPrompts(all []ReviewerPrompt) error {
	var problems []string
	for _, rule := range reviewerRules {
		if !slices.ContainsFunc(all, func(p ReviewerPrompt) bool { return p.Name == rule.name }) {
			problems = append(problems, "no prompt for the "+rule.name+" reviewer")
		}
	}
	if !slices.ContainsFunc(all, func(p ReviewerPrompt) bool { return p.Name == AdjudicatorName }) {
		problems = append(problems, "no prompt for the adjudicator")
	}
	for _, p := range all {
		if p.Name != AdjudicatorName && !slices.ContainsFunc(reviewerRules, func(r reviewerRule) bool { return r.name == p.Name }) {
			problems = append(problems, "a prompt for "+strconv.Quote(p.Name)+", which no rule picks")
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("/review's reviewers don't match their prompts: %s", strings.Join(problems, "; "))
	}
	return nil
}

func codeFile(path string) bool {
	base := path[strings.LastIndex(path, "/")+1:]
	if slices.Contains(codeNames, base) {
		return true
	}
	dot := strings.LastIndex(base, ".")
	return dot >= 0 && slices.Contains(codeExtensions, strings.ToLower(base[dot:]))
}

func SelectReviewers(all []ReviewerPrompt, change ReviewChange) ([]ReviewerPrompt, []SkippedReviewer) {
	code := slices.ContainsFunc(change.Files, func(f ReviewFile) bool { return codeFile(f.Path) })
	added := addedLines(change.Diff)
	var run []ReviewerPrompt
	var skipped []SkippedReviewer
	for _, rule := range reviewerRules {
		i := slices.IndexFunc(all, func(p ReviewerPrompt) bool { return p.Name == rule.name })
		switch {
		case i < 0:
			skipped = append(skipped, SkippedReviewer{Name: rule.name, Why: "Zest has no prompt for it"})
		case rule.applies(change, added, code):
			run = append(run, all[i])
		default:
			skipped = append(skipped, SkippedReviewer{Name: rule.name, Why: "no " + rule.topic + " in the change"})
		}
	}
	return run, skipped
}

func (r reviewerRule) applies(change ReviewChange, added []fileLines, code bool) bool {
	if r.always || (r.code && code) {
		return true
	}
	for _, re := range r.paths {
		if slices.ContainsFunc(change.Files, func(f ReviewFile) bool { return re.MatchString(f.Path) }) {
			return true
		}
	}
	for _, f := range added {
		if docFiles.MatchString(f.path) || (r.contentIn != nil && !r.contentIn.MatchString(f.path)) {
			continue
		}
		for _, re := range r.content {
			if re.MatchString(f.text) {
				return true
			}
		}
	}
	return false
}

type fileLines struct {
	path string
	text string
}

func addedLines(diff string) []fileLines {
	var files []fileLines
	var text strings.Builder
	path, inHunk := "", false
	flush := func() {
		if path != "" && text.Len() > 0 {
			files = append(files, fileLines{path: path, text: text.String()})
		}
		text.Reset()
	}
	for line := range strings.Lines(diff) {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			flush()
			path, inHunk = "", false
		case !inHunk && strings.HasPrefix(line, "+++ "):
			path = diffTarget(strings.TrimRight(strings.TrimPrefix(line, "+++ "), "\n"))
		case strings.HasPrefix(line, "@@"):
			inHunk = true
		case inHunk && strings.HasPrefix(line, "+"):
			text.WriteString(line[1:])
		}
	}
	flush()
	return files
}

func diffTarget(name string) string {
	if strings.HasPrefix(name, `"`) {
		if unquoted, err := strconv.Unquote(name); err == nil {
			name = unquoted
		}
	}
	if name == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(name, "b/")
}
