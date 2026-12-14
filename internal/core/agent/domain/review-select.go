package domain

import (
	"regexp"
	"slices"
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
	name    string
	always  bool
	code    bool
	paths   []string
	content []string
	topic   string
}

const AdjudicatorName = "adjudicator"

var reviewerRules = []reviewerRule{
	{name: "adversarial", always: true},
	{name: "security", always: true},
	{name: "slop", code: true, topic: "code"},
	{name: "architecture", code: true, topic: "code"},
	{name: "design-pattern", code: true, topic: "code"},
	{name: "css", paths: []string{`\.css$`, `\.s[ac]ss$`, `\.less$`}, content: []string{`<style[\s>]`, `\bstyled\.[a-z]+` + "`", `\bcss` + "`", `@emotion/`, `styled-components`}, topic: "stylesheets"},
	{name: "database", paths: []string{`(^|/)(migrations|migrate|alembic)/`, `\.sql$`, `(^|/)schema\.prisma$`, `(^|/)schema\.rb$`}, content: []string{`database/sql`, `\bsqlx\b`, `\bgorm\b`, `\bpgx\b`, `\bpsycopg`, `\bsqlalchemy\b`, `\bredis\b`, `\bRedis\b`, `\bprisma\b`, `\bknex\b`, `\bsequelize\b`, `\bmongoose\b`, `\bmysql\b`, `\bsqlite3?\b`, `(?i)\bselect\s+.+\s+from\s`, `(?i)\binsert\s+into\s`, `(?i)\bcreate\s+table\s`}, topic: "database code or migrations"},
	{name: "docker", paths: []string{`(^|/)Dockerfile$`, `(^|/)Containerfile$`, `\.Dockerfile$`, `(^|/)docker-bake\.hcl$`, `(^|/)compose[^/]*\.ya?ml$`, `(^|/)docker-compose[^/]*\.ya?ml$`}, topic: "Docker builds or Compose files"},
	{name: "go", paths: []string{`(^|/)go\.mod$`, `\.go$`}, topic: "Go code"},
	{name: "kubernetes", paths: []string{`(^|/)Chart\.yaml$`, `(^|/)kustomization\.yaml$`}, content: []string{`(?m)^\+apiVersion:\s`}, topic: "Kubernetes manifests"},
	{name: "opentelemetry", content: []string{`(?i)opentelemetry`, `\bOTEL_[A-Z_]+`, `(?m)^\+receivers:\s*$`}, topic: "OpenTelemetry setup"},
	{name: "python", paths: []string{`(^|/)pyproject\.toml$`, `(^|/)setup\.py$`, `(^|/)requirements[^/]*\.txt$`, `\.py$`}, topic: "Python code"},
	{name: "react", paths: []string{`\.jsx$`, `\.tsx$`}, content: []string{`"react"\s*:`, `from ['"]react['"]`}, topic: "React code"},
	{name: "terraform", paths: []string{`\.tf$`, `\.tofu$`, `\.tfvars$`, `\.tftest\.hcl$`, `(^|/)terragrunt\.hcl$`}, topic: "Terraform"},
	{name: "typescript", paths: []string{`\.ts$`, `\.tsx$`, `\.mts$`, `\.cts$`, `(^|/)tsconfig[^/]*\.json$`}, content: []string{`//\s*@ts-check`, `"checkJs"`, `\.d\.ts\b`}, topic: "TypeScript"},
	{name: "ui", paths: []string{`\.html?$`, `\.css$`, `\.jsx$`, `\.tsx$`, `\.vue$`, `\.svelte$`, `\.tmpl$`, `\.jinja$`, `\.erb$`}, content: []string{`(?m)^\+\s*<(div|span|button|form|template|section|input)[\s>]`, `\bclassName=`}, topic: "front-end code"},
	{name: "web-components", content: []string{`customElements\.define`, `from ['"]lit['"]`, `@microsoft/fast`, `@stencil/core`, `\bLitElement\b`}, topic: "custom elements"},
}

var codeExtensions = []string{
	".go", ".py", ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".mts", ".cts", ".rb", ".java", ".kt", ".kts", ".scala",
	".c", ".h", ".cc", ".cpp", ".hpp", ".cs", ".rs", ".swift", ".m", ".mm", ".php", ".pl", ".lua", ".sh", ".bash", ".zsh",
	".ex", ".exs", ".erl", ".hs", ".clj", ".dart", ".vue", ".svelte", ".sql", ".tf", ".tofu", ".r", ".jl", ".zig", ".nim",
	".groovy", ".fs", ".ml", ".elm",
}

var codeNames = []string{"Dockerfile", "Containerfile", "Makefile", "Justfile", "Rakefile", "Gemfile"}

func ReviewerNames() []string {
	names := make([]string, 0, len(reviewerRules))
	for _, r := range reviewerRules {
		names = append(names, r.name)
	}
	return names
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
	var run []ReviewerPrompt
	var skipped []SkippedReviewer
	for _, rule := range reviewerRules {
		i := slices.IndexFunc(all, func(p ReviewerPrompt) bool { return p.Name == rule.name })
		if i < 0 {
			continue
		}
		if rule.applies(change, code) {
			run = append(run, all[i])
			continue
		}
		skipped = append(skipped, SkippedReviewer{Name: rule.name, Why: "no " + rule.topic + " in the change"})
	}
	return run, skipped
}

func (r reviewerRule) applies(change ReviewChange, code bool) bool {
	if r.always || (r.code && code) {
		return true
	}
	for _, p := range r.paths {
		re := regexp.MustCompile(p)
		if slices.ContainsFunc(change.Files, func(f ReviewFile) bool { return re.MatchString(f.Path) }) {
			return true
		}
	}
	for _, p := range r.content {
		if regexp.MustCompile(p).MatchString(change.Diff) {
			return true
		}
	}
	return false
}
