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

- `make arch-check` refuses to pass when go-arch-lint's component-import check or vendor-import lock is off, and runs the struct-tag check over `internal/core` first, which also refuses an import of `encoding/json`, `encoding/xml`, `encoding/gob` or `reflect` there.
- `make lint` runs the comment check over every tracked and untracked, non-ignored file, then golangci-lint in every Go module of `GO_MODULES`. The comment check fails on a file type it neither checks nor lists as unable to carry comments: add the new type to `commentCheck` in `tools/repocheck/main.go`, on the right list. In Go files it lets through only directives as `go/ast` reads them under the `go` namespace: `//go:` with a lowercase letter or digit right after the colon, such as `//go:build` or `//go:embed`; `// go:x`, `//go :x` and `/*go:x*/` are still comments.
- `.githooks/pre-commit` runs `make comments` and nothing else, so the hook and CI can't disagree. The setup step is in `docs/development.md`.
- `tools/repocheck` is its own Go module, so it never enters Zest's `go.mod`. It fails when it checked no file at all, so a broken file list can't pass silently.
- Linters run through `go run <module>@<version>` with the version pinned in the Makefile, so they never enter `go.mod`.
- `make audit` runs the file, workflow, shell, Markdown, link and secret checks from images pinned by digest, and typos at the pinned `TYPOS_VERSION`; `.gitleaks.toml` allows only the specs' dummy key. Never widen that allowlist to pass a scan: remove the secret, and rotate it if it was real. Never add a misspelling to `.typos.toml` or switch off a markdownlint rule to pass: fix the text.
- `make check` also runs `go fix -diff` and `go mod tidy -diff` on every module, the changelog check (`CHANGELOG.md`'s newest release must be `VERSION`) and the instructions check (`CLAUDE.md` within `INSTRUCTIONS_MAX_BYTES`, every rule file linked and scoped by `paths:`). Raising that budget is a gate change: move scoped rules out first.
- `make size`, the last step of `make check`, builds `zest` and fails when it is larger than `BINARY_MAX_BYTES` (55 MiB, 57,671,680 bytes). Raising the limit is a gate change: find what grew first.
- `make cross-build` and `make vuln` cover every release target and every Go module; CI's `verify` job runs them with `make check` and `make audit`, then fails if the tree changed.
- CI runs the main suite on macOS in parts that `scripts/suite-part.sh` works out from the spec files, so a new spec file needs no list to edit, only an ID in `proctor/manifest.yaml` that is its file name without `.yaml`. Its `check` fails a part whose report doesn't hold exactly the part's scenarios. The required check `Proctor on macOS (loopback, not authoritative)` passes only when every part passed; keep its name and its `always()`, since GitHub counts a skipped required check as passed.
- Workflow actions are pinned by full commit SHA. The version each SHA stands for is listed in `docs/development.md`, since the files can't carry comments; `make pins` fails when a pin is missing there.
- The workflow guard requires the owner's `review-override` label, added after the latest push or edit, on any pull request that changes `.github/`, `scripts/`, `tools/`, either Proctor suite, the `Makefile`, a linter config anywhere or `.gitleaks.toml`. Keep its `GUARDED` list, CODEOWNERS and `.github/rulesets/` in step with the live settings.
