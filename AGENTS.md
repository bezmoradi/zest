# AGENTS.md

Zest is a minimalist terminal coding agent in Go: one binary, `zest`, that sends a request to a model and runs the model's `bash` and `edit` calls only after the user approves them.

Before you change a file, read every rule file below that covers it; your tool may load none.

## Rules that apply everywhere

- **No Go test files.** Never add `*_test.go` or `testdata/`. Proctor specifications under `proctor/` are the only automated tests; what they can't reach is a hand check in `docs/hand-checks.md`.
- **No comments** in any file, Python docstrings and HTML comments in Markdown included. `scripts/lint.sh comments` fails on any, and on an unknown file type. A rule's reason goes into the narrowest rule file or `docs/development.md`. Exceptions: `go.mod`'s `// indirect` and Go directives such as `//go:build`.
- **Never use a real API key.** Runs under test use a dummy key, the provider's address pointing at Proctor's simulator, and their own `ZEST_HOME`. Never read or use `~/.claude` or the maintainer's key; the maintainer runs real-API checks by hand. No secret goes into a file, a log or a commit.
- **Never weaken a gate to get a green build**: not `.go-arch-lint.yml`, `.golangci.yml`, a script's check, a Proctor spec, a timeout or an assertion. Fix the code, or stop and ask.
- **The dependency rule**: `cmd → adapters → services → ports ← domain`. `scripts/check-arch.sh` enforces it.
- **Nothing extra.** No dead code, no option or layer without a use today, no new dependency without the owner's OK, no code copied from others' projects.
- **No backward compatibility.** Change every caller with it and delete the old version: no shims, no aliases. Stored data gets a one-time migration, never code that reads both formats.
- **No hidden errors.** Handle an error or return it with context, and never fall back silently to a default.
- **Fix what you find.** A fault you meet, however small or old, gets its own commit, or a report if too big. Ask the owner before a step hard to undo.
- **Prove it.** A change in behavior has a spec, or else a hand check, that failed before it and passes after it, and the docs, usage text and `CHANGELOG.md` change with it. Report what you ran, what failed and what you didn't check.
- **A subagent runs only the Proctor specs it added or updated,** never a full suite. The main agent runs every suite once, after the last merge.

## Commands

```text
make build    build ./zest
make proctor  build, then run the main suite
sh scripts/verify.sh  every check and suite, with PASS, FAIL or NOT RUN
sh scripts/lint.sh NAME  one static check; no name lists them
sh scripts/check-go.sh modules|cross|vulnerabilities
sh scripts/check-arch.sh  import rules, core tags, WebAssembly gates
sh scripts/check-build.sh  build and run zest
```

Before every commit, run `scripts/lint.sh` for `comments` and `go`, `scripts/check-go.sh modules` and `scripts/check-arch.sh`, and the other `lint.sh` checks for what you touched; CI runs all of them. `docs/development.md` has the setup and the other suites.

## Rules for a folder

| Read | Before you change |
|---|---|
| [core](internal/core/AGENTS.md) | the core |
| [adapters](internal/adapters/AGENTS.md) | any adapter |
| [tui](internal/adapters/frontends/tui/AGENTS.md) | a screen |
| [providers](internal/adapters/providers/AGENTS.md) | a model provider |
| [extensions](internal/adapters/extensions/AGENTS.md) | the extension host |
| [tools](internal/adapters/tools/AGENTS.md) | a tool the model calls |
| [cmd/zest](cmd/zest/AGENTS.md) | the wiring or a shell command |
| [proctor](proctor/AGENTS.md) | any spec or suite |
| [proctor/main](proctor/main/AGENTS.md) | the main suite, its drivers and environment |
| [splitproxy](proctor/main/tools/splitproxy/AGENTS.md) | a spec that splits, breaks or holds network answers |
| [scripts](scripts/AGENTS.md) | a script or a linter |
| [repocheck](tools/repocheck/AGENTS.md) | `repocheck` |
| [.github](.github/AGENTS.md) | a workflow, CODEOWNERS or a ruleset |

## Rules for several folders

| Read | Before you change |
|---|---|
| [keys](docs/rules/keys.md) | code that reads an API key, or writes text that could hold one: journal, log, error, screen, tool result |
| [trust](docs/rules/trust.md) | approvals, settings, what a project can influence, text shown in a terminal |
| [processes](docs/rules/processes.md) | code that starts, signals or ends a process, or sets its environment |
| [sign-ins](docs/rules/sign-ins.md) | a browser sign-in, or a file of secrets |
| [shell-and-screens](docs/rules/shell-and-screens.md) | a `zest` command, a screen or `configs/` |
| [screen-specs](docs/rules/screen-specs.md) | a spec that types into Zest or reads its screen |
| [gates](docs/rules/gates.md) | a check, a linter config, the `Makefile`, `CHANGELOG.md` or a rule file |

## Where a new rule goes

| Where it can be broken | Its home |
|---|---|
| in one folder | that folder's `AGENTS.md`, the deepest that covers it |
| in several folders | a file in `docs/rules/` |
| everywhere | here |

List those files first; the subject misleads. State a rule once, and only what the code doesn't show. A new file needs a row above.
