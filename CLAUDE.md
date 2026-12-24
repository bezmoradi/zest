# CLAUDE.md

Zest is a minimalist coding agent for the terminal, written in Go: one binary, `zest`, that sends a request to Claude and runs the model's `bash` and `edit` calls only after the user approves them. This file holds only what applies everywhere; the rest is scoped (see the index below).

## Rules that apply everywhere

- **No Go test files.** Never add `*_test.go` or `testdata/`. Proctor specifications under `proctor/` are the only automated tests; what they can't reach is a hand check in `docs/hand-checks.md`.
- **No comments** in any file: code, configuration, scripts, Python docstrings, HTML comments in Markdown. `make lint` fails on any, and on a file type it doesn't know. The reason behind a rule goes into the narrowest instruction file or `docs/development.md`. The only exceptions are `go.mod`'s `// indirect` markers, which Go itself writes, and Go directives: `//go:` directly followed by a lowercase letter or digit, such as `//go:build`.
- **Never use a real API key.** Runs under test use a dummy key, `ANTHROPIC_BASE_URL` pointing at Proctor's simulator, and their own `ZEST_HOME`. Never read or use `~/.claude` or the maintainer's key; real-API checks are run by the maintainer by hand.
- **Never weaken a gate to get a green build**: not `.go-arch-lint.yml`, `.golangci.yml`, the Makefile checks, a Proctor spec, a timeout or an assertion. Fix the code instead, or stop and ask.
- **The dependency rule**: `cmd → adapters → services → ports ← domain`. The core (`internal/core/**`) uses only the standard library and other core packages. `make arch-check` enforces it.
- **No serialization tags in the core.** Wire formats belong to adapters; `make arch-check` fails on any struct tag under `internal/core/`, and on a JSON, XML, gob or reflect import there.

## Commands

```text
make build        build ./zest
make check        gofmt, go vet, golangci-lint, the comment, tag, architecture and pin checks, go fix, go mod tidy, the changelog, this file's size and the binary's size
make vuln         govulncheck on every Go module
make cross-build  build and vet for every release target
make audit        file hygiene, workflow lint, shellcheck, Markdown, spelling, links and the secret scan; needs Docker and typos
make proctor      build, then run the main Proctor suite
make proctor-macos  run the Mac-only suite
make proctor-docker  run the Docker suite (the isolation specs); needs Docker
```

Run `make check` before every commit, and `make audit` before one that touches workflows, shell scripts, Markdown or anything key-shaped; CI runs all of them.

## Where the rules live

| File | Covers |
|---|---|
| [`internal/core/CLAUDE.md`](internal/core/CLAUDE.md) | The aggregates, their layers, the hubs, what the core may import |
| [`internal/adapters/CLAUDE.md`](internal/adapters/CLAUDE.md) | Adapter categories, wire formats, how an adapter plugs into a port |
| [`.claude/rules/dependency-rule.md`](.claude/rules/dependency-rule.md) | Import rules between layers and aggregates, and how to fix a violation |
| [`.claude/rules/ports.md`](.claude/rules/ports.md) | How ports are named, filed and kept small enough for every implementation |
| [`.claude/rules/security-and-secrets.md`](.claude/rules/security-and-secrets.md) | The API key, untrusted project content, strict decoding, terminal output |
| [`.claude/rules/proctor.md`](.claude/rules/proctor.md) | Writing and running Proctor specifications |
| [`.claude/rules/build-gates.md`](.claude/rules/build-gates.md) | The Makefile checks, the linter configs and CI |
| [`docs/development.md`](docs/development.md) | Setup, tool versions and the reasons behind the build configuration |
