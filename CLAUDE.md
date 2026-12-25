# CLAUDE.md

Zest is a minimalist coding agent for the terminal, written in Go: one binary, `zest`, that sends a request to a Claude or OpenAI model and runs the model's `bash` and `edit` calls only after the user approves them. This file holds only what applies everywhere; the rest is scoped (see the index below).

## Rules that apply everywhere

- **No Go test files.** Never add `*_test.go` or `testdata/`. Proctor specifications under `proctor/` are the only automated tests; what they can't reach is a hand check in `docs/hand-checks.md`.
- **No comments** in any file: code, configuration, scripts, Python docstrings, HTML comments in Markdown. `scripts/lint.sh comments` fails on any, and on a file type it doesn't know. The reason behind a rule goes into the narrowest instruction file or `docs/development.md`. The only exceptions are `go.mod`'s `// indirect` markers, which Go itself writes, and Go directives: `//go:` directly followed by a lowercase letter or digit, such as `//go:build`.
- **Never use a real API key.** Runs under test use a dummy key, `ANTHROPIC_BASE_URL` pointing at Proctor's simulator, and their own `ZEST_HOME`. Never read or use `~/.claude` or the maintainer's key; real-API checks are run by the maintainer by hand.
- **Never weaken a gate to get a green build**: not `.go-arch-lint.yml`, `.golangci.yml`, a script's check, a Proctor spec, a timeout or an assertion. Fix the code instead, or stop and ask.
- **The dependency rule**: `cmd → adapters → services → ports ← domain`. The core (`internal/core/**`) uses only the standard library and other core packages. `scripts/check-arch.sh` enforces it.
- **No serialization tags in the core.** Wire formats belong to adapters; it fails on any struct tag under `internal/core/`, and on a JSON, XML, gob or reflect import there.

## Commands

```text
make build        build ./zest
make proctor      build, then run the main suite
make proctor-container  the main suite as in CI; needs Docker
make proctor-macos  the Mac-only suite
make proctor-docker  the isolation specs; needs Docker
sh scripts/verify.sh   every check and suite, with PASS, FAIL or NOT RUN
sh scripts/lint.sh NAME   one static check, golangci-lint (go) included; no name lists them
sh scripts/check-go.sh modules|cross|vulnerabilities
sh scripts/check-arch.sh   import rules, core tags, WebAssembly gates
sh scripts/check-build.sh   build and run zest
```

Before every commit, run `scripts/lint.sh` for `comments` and `go`, `scripts/check-go.sh modules` and `scripts/check-arch.sh`, and the other `lint.sh` checks for what you touched; CI runs all of them.

## Where the rules live

| File | Covers |
|---|---|
| [`internal/core/CLAUDE.md`](internal/core/CLAUDE.md) | The aggregates, their layers, the hub, what the core may import |
| [`internal/adapters/CLAUDE.md`](internal/adapters/CLAUDE.md) | Adapter categories, wire formats, how an adapter plugs into a port |
| [`.claude/rules/dependency-rule.md`](.claude/rules/dependency-rule.md) | Import rules between layers and aggregates, and how to fix a violation |
| [`.claude/rules/ports.md`](.claude/rules/ports.md) | How ports are named, filed and kept small enough for every implementation |
| [`.claude/rules/security-and-secrets.md`](.claude/rules/security-and-secrets.md) | The API key, untrusted project content, strict decoding, terminal output |
| [`.claude/rules/proctor.md`](.claude/rules/proctor.md) | Writing and running Proctor specifications |
| [`.claude/rules/build-gates.md`](.claude/rules/build-gates.md) | The checks in `scripts/`, the linter configs and CI |
| [`docs/development.md`](docs/development.md) | Setup, tool versions and the reasons behind the build configuration |
