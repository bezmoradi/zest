---
paths:
  - "Makefile"
  - ".go-arch-lint.yml"
  - ".golangci.yml"
  - "tools/**"
  - "scripts/check-files.sh"
  - ".gitleaks.toml"
  - ".github/CODEOWNERS"
  - ".github/workflows/**"
---

# Build gates

Everything here fails the build, and a change that silences a gate is easy to miss in review because it sits in a config file. Never weaken a gate to get a green build.

- `make arch-check` refuses to pass when go-arch-lint's component-import check or vendor-import lock is off, and runs the struct-tag check over `internal/core` first.
- `make lint` runs the comment check over every tracked and untracked, non-ignored file, then golangci-lint.
- `tools/repocheck` is its own Go module, so it never enters Zest's `go.mod`. It fails when it checked no file at all, so a broken file list can't pass silently.
- Linters run through `go run <module>@<version>` with the version pinned in the Makefile, so they never enter `go.mod`.
- `make audit` runs the file, workflow, shell, link and secret checks from images pinned by digest; `.gitleaks.toml` allows only the specs' dummy key. Never widen that allowlist to pass a scan: remove the secret, and rotate it if it was real.
- `make cross-build` and `make vuln` cover every release target and every Go module; CI's `verify` job runs them with `make check` and `make audit`, then fails if the tree changed.
- Workflow actions are pinned by full commit SHA. The version each SHA stands for is listed in `docs/development.md`, since the files can't carry comments; `make pins` fails when a pin is missing there.
- The workflow guard requires the owner's `review-override` label, added after the latest push, on any pull request that changes `.github/`, `scripts/`, `tools/`, either Proctor suite, the `Makefile`, a linter config or `.gitleaks.toml`. Keep its `GUARDED` list, CODEOWNERS and `.github/rulesets/` in step with the live settings.
