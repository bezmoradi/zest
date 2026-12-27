# Gates

Everything here fails the build, and a change that silences a gate is easy to miss in review because it sits in a config file. Never weaken a gate to get a green build. [`scripts/`](../../scripts/AGENTS.md), [`tools/repocheck/`](../../tools/repocheck/AGENTS.md) and [`.github/`](../../.github/AGENTS.md) have rules of their own.

## Imports

`scripts/check-arch.sh` (go-arch-lint, deny by default) names the component and the import. Move the code to the layer it belongs to, or add a port so the dependency points inward. Never add a `mayDependOn` entry or a component to `.go-arch-lint.yml` just to make the check pass: a new cross-aggregate pair is a design decision, so raise it instead of adding it quietly. `docs/embed.go` is a component of its own, `docs`, which imports nothing of Zest's and which only `cmd` may import: it holds the embedded user documents and no logic. The script also refuses to pass when go-arch-lint's component-import check or vendor-import lock is off.

## Linter configs

- `.gitleaks.toml` allows only the specs' dummy key. Never widen that allowlist to pass a scan: remove the secret, and rotate it if it was real.
- Never add a misspelling to `.typos.toml` or switch off a markdownlint rule to pass: fix the text.

## What must agree

- `scripts/lint.sh changelog` wants `CHANGELOG.md`'s newest release to be `VERSION`.
- `instructions` wants the root `AGENTS.md` within `instructions_max_bytes`, a link in it to every other `AGENTS.md` and every file in `docs/rules/`, and no `CLAUDE.md` or `.claude/rules/`. Raising that budget is a gate change: move scoped rules out first.
- `settings` wants the table of settings in `docs/reference/commands.md` to match `settingsTable` in the `tui` adapter, and that table to have a row for every key of a single setting in `configs/`.
- `suites` also wants both JSON Lines schemas to name the same fields.
- `comments` fails on a file type it neither checks nor lists as unable to carry comments: add the new type to `commentCheck` in `tools/repocheck/main.go`, on the right list.

## Before a merge

CI has no macOS job. Run the main suite on a Mac before a pull request that changes Zest's code or the main suite merges, and put the result in the pull request; `docs/development.md` has the command and the reason.
