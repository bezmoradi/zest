# Gates

Everything here fails the build, except `rules`, which only reports, and a change that silences a gate is easy to miss in review because it sits in a config file. Never weaken a gate to get a green build. [`scripts/`](../../scripts/AGENTS.md), [`tools/repocheck/`](../../tools/repocheck/AGENTS.md) and [`.github/`](../../.github/AGENTS.md) have rules of their own.

## Imports

`scripts/check-arch.sh` (go-arch-lint, deny by default) names the component and the import. Move the code to the layer it belongs to, or add a port so the dependency points inward. Never add a `mayDependOn` entry or a component to `.go-arch-lint.yml` just to make the check pass: a new cross-aggregate pair is a design decision, so raise it instead of adding it quietly. `docs/embed.go` is a component of its own, `docs`, which imports nothing of Zest's and which only `cmd` may import: it holds the embedded user documents and no logic. The script also refuses to pass when go-arch-lint's component-import check or vendor-import lock is off.

## Items on the screen

`scripts/check-arch.sh` also runs `repocheck items`. When it fails, change the item or the data it gets, not the check:

- `internal/adapters/frontends/parts` imports only what `itemImports` lists, uses only the types and constants of the contract, and has no package variable. Its function `Items` takes nothing and returns one plain list of names and functions. `Conversation` takes nothing and returns the marks and patterns; the core's `CheckDrawing` says what a pattern may be, and Zest doesn't start with one that breaks it.
- A mark of the conversation is written once, in `frontends/parts/marks.go`, with the ASCII sign that stands in for it on a terminal that draws it two cells wide. The `tui` adapter puts either in while it reads the patterns, so a stand-in reaches no other text. `symbols.go` holds the stand-ins for every symbol inside a text, other people's words included; where both name a symbol, they must agree. `theme.go` and `view.go` write `✓`, `•` and `─` a second time, for lists, frames and lines, which no pattern draws; `ownSymbols` in `tools/repocheck/patterns.go` names them.
- What no pattern may draw is in `exceptions.go` of the `tui` adapter, and its marks stand there alone. The core lists them in `OwnMarks`, each with its ASCII stand-in and the symbols that look like it; `Before` names the kinds of text that may have one all the same, such as `›` before a prompt. `CheckDrawing` refuses a pattern or a theme that uses one elsewhere, that gives two of the marks that say who speaks the same symbol, that draws in the role `warning`, or that puts an answer or a command's output at the left edge without a mark, where its words could pass for Zest's own line. The check compares the list with every symbol in `exceptions.go`.
- `tools/repocheck/safety.go` names what shows how freely Zest may act, such as `/permissions` and two rows of `/status`, and fails when one loses its mark of safety, when the drawing stops reading it, or when the core lets a theme name such a row. A new place of that kind goes into `safetyMarked`.
- `tools/repocheck/asks.go` follows the calls inside the `tui` adapter and fails when a file in `ownDrawing`, such as the approval question, or a function in `ownFunctions`, such as the panel with its trust questions and the row that says `read-only`, reaches a pattern, directly or through another function. It doesn't see a function handed over as a value from outside such a file.
- Only `default.json`, the default layout as a theme file, and `default-layout.go`, the row under a screen, name an item in the `tui` adapter. The second holds only its one table, and the adapter embeds no other file. `itemWords` is for a file where the same word means something else.
- The data an item gets and the text it gives, in `internal/core/screen/domain`, hold only exported fields of kinds that JSON carries, and have no methods.

## Linter configs

- `.gitleaks.toml` allows only the specs' dummy key. Never widen that allowlist to pass a scan: remove the secret, and rotate it if it was real.
- Never add a misspelling to `.typos.toml` or switch off a markdownlint rule to pass: fix the text.

## What must agree

- The newest release heading in `CHANGELOG.md` is the only place that holds the version: `scripts/newest-release.sh` reads it, and nothing states it again.
- `instructions` wants the root `AGENTS.md` within `instructions_max_bytes`, a link in it to every other `AGENTS.md` and every file in `docs/rules/`, and no `CLAUDE.md` or `.claude/rules/`. Raising that budget is a gate change: move scoped rules out first.
- `settings` wants the table of settings in `docs/reference/commands.md` to match `settingsTable` in the `tui` adapter, and that table to have a row for every key of a single setting in `configs/`.
- `commands` wants every `/` command that `docs/`, `README.md` and the built-in guide name to exist. Fix the document; a word goes into `pathsInDocuments` only when it is a path.
- `go` also runs `repocheck typed`: in the folders that hold Zest's own messages, every `zest` command, `/` command and option stands in backticks, and an error that names one is made with `conversation.OwnErrorf`, since a screen shows the backticks of any other error as someone else's words. The check reads the texts written in the first argument of `fmt.Errorf` and `errors.New` and in a field named `Problem`. It can't see a command that comes from a constant, a variable or a helper, nor an `err.Error()` put into another text, which loses the mark: pass `conversation.OwnWords(err)` on with it. A flag's description in `--help` stands plain, since pflag takes a word in backticks for the name of the flag's value. The check knows Zest's commands from the code, not other programs' ones such as `git push`: check those yourself.
- `go` also runs `repocheck screens`, which wants a one-cell stand-in for each symbol the `tui` adapter draws, in `symbols.go` or beside the mark in `frontends/parts`, or a place in the check's `oneCellSymbols` when Unicode doesn't list the symbol's width as ambiguous. A symbol the core sends to the screen isn't covered: check it yourself. `directDrawing` names the files of the adapter that still draw texts of their own and not through the contract in `internal/core/screen/domain`. A file that only hands words to one of the messages in `takesWords` isn't one of them; one that brings a sign, an indent or a style is. What a message is given has to start as words do, with a letter, a digit, a quote or a backtick. The check follows constants and the file's own variables, but not what another function gives back. A record, a report and what a function that gives one is called with may hold no mark, escape or line break in such a text, and none may start with `!` and a space, which is Zest's warning. `directDrawing` only gets shorter: never add a file, and take one off when the check says so. It also fails on a bare `.Error()` in a colored message, and on a text cleaned past `part-code.go` ([trust](trust.md)).
- `suites` also wants both JSON Lines schemas to name the same fields, and each hand check in `docs/hand-checks.md` to have a number of its own: the newer of two takes the next free one.
- `rules` only reports where code outside the core compares with a number of the core itself. Read its new lines (`scripts/lint.sh rules COMMIT`) as a question: does this decision belong in the core?
- `comments` fails on a file type it neither checks nor lists as unable to carry comments: add the new type to `commentCheck` in `tools/repocheck/main.go`, on the right list.

## Before a merge

CI has no macOS job. Run the main suite on a Mac before a pull request that changes Zest's code or the main suite merges, and put the result in the pull request; `docs/development.md` has the command and the reason.
