---
paths:
  - "Makefile"
  - ".go-arch-lint.yml"
  - ".golangci.yml"
  - "tools/**"
  - ".github/workflows/**"
---

# Build gates

Everything here fails the build, and a change that silences a gate is easy to miss in review because it sits in a config file. Never weaken a gate to get a green build.

- `make arch-check` refuses to pass when go-arch-lint's component-import check or vendor-import lock is off, and runs the struct-tag check over `internal/core` first.
- `make lint` runs the comment check over every tracked and untracked, non-ignored file, then golangci-lint.
- `tools/repocheck` is its own Go module, so it never enters Zest's `go.mod`. It fails when it checked no file at all, so a broken file list can't pass silently.
- Linters run through `go run <module>@<version>` with the version pinned in the Makefile, so they never enter `go.mod`.
- Workflow actions are pinned by full commit SHA. The version each SHA stands for is listed in `docs/development.md`, since the files can't carry comments.
