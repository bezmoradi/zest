---
paths:
  - "Makefile"
  - ".go-arch-lint.yml"
  - ".golangci.yml"
  - "tools/**"
  - "scripts/**"
  - ".githooks/**"
  - ".gitleaks.toml"
  - ".typos.toml"
  - ".markdownlint-cli2.yaml"
  - "CHANGELOG.md"
  - "CLAUDE.md"
  - ".github/CODEOWNERS"
  - ".github/workflows/**"
---

# Build gates

Everything here fails the build, and a change that silences a gate is easy to miss in review because it sits in a config file. Never weaken a gate to get a green build.

- `scripts/check-arch.sh` refuses to pass when go-arch-lint's component-import check or vendor-import lock is off, and runs the struct-tag check over `internal/core` first, which also refuses an import of `encoding/json`, `encoding/xml`, `encoding/gob` or `reflect` there.
- `scripts/lint.sh NAME` runs one static check. `go` is golangci-lint in every Go module `scripts/go-modules.sh` lists. `comments` reads every tracked and untracked, non-ignored file and fails on a file type it neither checks nor lists as unable to carry comments: add the new type to `commentCheck` in `tools/repocheck/main.go`, on the right list. In Go files it lets through only directives as `go/ast` reads them under the `go` namespace: `//go:` with a lowercase letter or digit right after the colon, such as `//go:build` or `//go:embed`; `// go:x`, `//go :x` and `/*go:x*/` are still comments.
- `.githooks/pre-commit` runs the comment check on the staged files; `.githooks/pre-push` runs on a Mac what CI can't: the build and the Mac suite. The setup step is in `docs/development.md`.
- `tools/repocheck` is its own Go module, so it never enters Zest's `go.mod`. It fails when it checked no file at all, so a broken file list can't pass silently.
- Linters run through `go run <module>@<version>` with the version pinned in the script that runs them, so they never enter `go.mod`.
- The other linters run from images pinned by digest in `scripts/lint.sh`, and typos from a pinned download. Each gets its config by name, so no file a pull request adds can switch one off; keep it that way, and try a planted fault plus a stray config when you add a linter. `.gitleaks.toml` allows only the specs' dummy key. Never widen that allowlist to pass a scan: remove the secret, and rotate it if it was real. Never add a misspelling to `.typos.toml` or switch off a markdownlint rule to pass: fix the text.
- `scripts/check-go.sh modules` runs gofmt, `go vet`, `go fix -diff` and `go mod tidy -diff` on every module, `cross` builds and vets every release target, and `vulnerabilities` runs govulncheck. A loop never stops at the first failure: it goes on and names all of them.
- `scripts/lint.sh changelog` wants `CHANGELOG.md`'s newest release to be `VERSION`, and `instructions` wants `CLAUDE.md` within `instructions_max_bytes` and every rule file linked and scoped by `paths:`. Raising that budget is a gate change: move scoped rules out first. `settings` wants the table of settings in `docs/reference/commands.md` to match `settingsTable` in the `tui` adapter, and that table to have a row for every key of a single setting in `configs/`. `suites` also wants both JSON Lines schemas to name the same fields.
- `scripts/rehearse-release.sh` builds and checks the release archives of a commit, as the release workflow does. `scripts/check-release.sh` fails when a binary is larger than `binary_max_bytes` (48 MiB, 50,331,648 bytes). Raising the limit is a gate change: find what grew first.
- CI runs these in parallel jobs, all of them required. A new job on pull requests goes into `.github/rulesets/main.json` or into the `needs` of a required job with `if: always()`, and a required job has no other `if` and no path filter; `scripts/lint.sh required` checks it. The live ruleset is the owner's to change.
- CI has no macOS job. Run the main suite on a Mac before a pull request that changes Zest's code or the main suite merges, and put the result in the pull request; `docs/development.md` has the command and the reason.
- Workflow actions are pinned by full commit SHA. The version each SHA stands for is listed in `docs/development.md`, since the files can't carry comments; `scripts/lint.sh pins` fails when a pin is missing there.
- The workflow guard requires the owner's `review-override` label, newer than the latest push and the last change of the base branch, on any pull request that changes `.github/`, `.githooks/`, `scripts/`, `tools/`, a Proctor suite, the `Makefile`, a linter config anywhere or `.gitleaks.toml`. Keep its `GUARDED` list, CODEOWNERS and `.github/rulesets/` in step with the live settings.
