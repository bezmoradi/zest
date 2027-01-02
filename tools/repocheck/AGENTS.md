# tools/repocheck

[`docs/rules/gates.md`](../../docs/rules/gates.md) holds for every check here.

- This is its own Go module, so it never enters Zest's `go.mod`.
- A check fails when it checked no file at all, so a broken file list can't pass silently.
- In Go files `comments` lets through only directives as `go/ast` reads them under the `go` namespace: `//go:` with a lowercase letter or digit right after the colon, such as `//go:build` or `//go:embed`; `// go:x`, `//go :x` and `/*go:x*/` are still comments.
- `settings` asks no row in `/settings` for `provider.<name>.models.…`: these keys hold a model's name, which can have dots, so the config file keeps them out of `SettableKeysWith`, and the screen never gets them.
