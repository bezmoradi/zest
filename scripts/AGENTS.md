# scripts

[`docs/rules/gates.md`](../docs/rules/gates.md) holds for every check here.

- Linters run through `go run <module>@<version>` with the version pinned in the script that runs them, so they never enter `go.mod`.
- The other linters run from images pinned by digest in `lint.sh`, and typos from a pinned download. Each gets its config by name, so no file a pull request adds can switch one off; keep it that way, and try a planted fault plus a stray config when you add a linter.
- A loop over modules, targets or files never stops at the first failure: it goes on and names all of them.
- `check-release.sh` fails when a binary is larger than `binary_max_bytes` (48 MiB, 50,331,648 bytes). Raising the limit is a gate change: find what grew first.
