# Terminal screens

[Shell and screens](../../../../docs/rules/shell-and-screens.md) holds here too.

- **Anything a second screen could show or do is a component from its first use.** This covers looks, such as a title, a row, a message line or a key hint, and behavior, such as moving in a list. Don't draw it in the screen first and share it later: by then the copies differ.
- **Look for a component before you write one.** When one almost fits, extend it, so every screen gets the change.
- **A screen gives a component content, never looks:** no color, indent, arrow or column width.
- **A component takes only what a screen gives it today.** One caller is enough for a component; an option no screen sets is dead code.
- **If you see the arrow, Enter works.** A row without something for Enter to do has no arrow, and the selection passes it.
- **A mark is never a character Unicode lists as an emoji,** such as `▶` or `⚙`, not even one that is text by default: some terminals draw it in color and two columns wide, over the space behind it.
- **No title repeats the command.** The command the user typed stands right above its first screen, which says only what the command doesn't: a detail, such as a count, or the title of a question or of a request for something, such as `Name the prompt`. A panel's `name` is empty when its own command opened it and is the title otherwise, so `show`, not the screen, decides; a report's first `title` stays empty, since only commands show reports. A screen behind the first one, or one no typed command opened, has a title.
- **A screen in the input's place never ends with an empty row of its own.** `row-under.go` puts the gray row under it and the empty row between, and `approvalRoom` counts both. The exception is a list that keeps rows free so nothing jumps: `settled` for one that scrolls, and the text about a row for the longest one.
- **What stands around the input, and what gives way first in a narrow window, is data in `default.json`, a theme file like a user's, read the same way; the row under a screen is in `default-layout.go`.** No other file here names an item, so an item someone else writes can be treated like Zest's own. `read-only` and `autopilot on` aren't items: the screen draws them itself, so no item can hide or imitate them. What a theme may place, hide or draw another way is a rule of the core (`screen/domain`: `layout.go`, `restyle.go`, `mark.go`).
- **A key the user can change is never compared or named as text.** `OwnKeys` in `core/screen/domain` lists those actions: `actionOf` says which one a pressed key has in this place, and `keyOf` gives the key's name for a hint. An approval, a panel and a field keep Zest's own keys (`keysHere`).
- **What only one screen can ever have stays in that screen,** such as the approval prompt's frame.

A component is a file `part-*.go` here. `tools/repocheck screens`, part of `scripts/lint.sh go`, fails when another file draws what a component owns; its table `sharedParts` names each and what to call instead. A new component gets a row there.

| Component | A screen gives |
|---|---|
| `part-record.go` | the texts of a row, each with its role; a row is a `screen.Record`, which holds words and the name of what Enter does, and never a width, a color or a mark; the core refuses a role or a state a record can't have, and the row then shows why; `actions` keeps what each name does |
| `part-list.go` | the records of a list one moves in; the facts under the last row, as lines or as rows with a label and a value, and the notes under the list, with the empty rows around both |
| `part-panel.go` | a screen that is one list: `openScreen` takes a function that gives its rows, facts and problem, each row with what Enter does; `askText` and `askChoice` ask for more, `askToConfirm` asks once more with the no first, `saveOnScreen` saves and shows the list again, `answerRow` says why a row can't change |
| `part-report.go` | a report's detail, groups, rows and closing line, a file's diff as a group, and what Enter does on a row; `showStartable` takes what the rows do and opens a list when one does something; `showReport` is for a report without that, and prints it when it fits the window |
| `part-code.go` | a text with its commands in backticks; `prose` draws them in the color of code, or in backticks without colors. What the user approves, and other people's texts, don't go through it |
| `part-line.go` | what stands at the left, in the center and at the right of a line across the window |
| `part-items.go` | nothing: it places what the items of `frontends/parts` say, and Zest's own `read-only` and `autopilot on`, as the theme and `default-layout.go` say |
| `part-title.go` | a title and what stands beside it: a detail or a panel's keys, which start the line where there is no title |
| `part-field.go` | a field's text and cursor, or a filter, beside a title where there is one |
| `part-filter.go` | every choice of a list, each with the text to search; it gives those that match what was typed, and how many |
| `part-keys.go` | which hints to join, a letter key in them as a capital; the pressed key, which `strokeOf` names, a letter always as the small one, however Shift, Caps Lock or the terminal sent it |
| `part-move.go` | the key and the number of rows: moving in a list goes round, moving in a report or scrolling a text stops at its ends |
| `part-server.go` | what checks a name and a key, opens a server, tests its model and saves both; the form asks for them step by step, or tests one given model, and says when it is `saved` or `left` |
| `part-time.go` | when something happened; it is shown in the user's own time zone |
| `part-message.go` | a message as text of a `kind`; `exceptions.go` has the warnings, errors and calls, which no pattern draws |
| `part-pattern.go` | nothing: it turns the patterns of `frontends/parts` into indents, marks and styles, and puts rows into a slot |
| `part-answer.go` | the parsed blocks of an answer, and a text inside one |
| `part-result.go` | how a call ended, the output under it, and that of the user's own command |
| `part-work.go` | what the line that shows work says, how long it took and its keys, in the order the pattern has; a hint; a message that waits |
| `part-step.go` | the steps of the first start, as records: asked, ended or with a warning |
| `part-prompt.go` | what the user sent, now or in an earlier session, and a note under it |

Titles are bold and white, with their detail in gray beside them, an empty line above each group, and rows two columns further right. Names and values are white, descriptions gray. The selected row has a green name and `▸` and a white description. A theme changes all of this through the patterns `list` and `report`: a list draws with `th.inList()`, a report with `th.inReport()`. Warnings, errors and states keep their colors, given as a role in a record or a `kind` in a message.

## What a theme file never changes

What keeps the user safe has the built-in default's colors: a question before something runs or changes, `read-only` and autopilot's label, the line of a call, a failed result, a warning, an error. `newTheme` decides it, and `theme.of` says which kinds are such. Under a question (`asks`) the row shows every item it has, also one the theme hides.

- **A new warning, error or command needs nothing:** its `kind` or role, or `th.warning`, `th.danger` or `th.command`, is right. Nor does a gray message printed with `commitNote` or `commitInfo`. A gray or green text of a safety item in another place, such as a green result or a detail under `✓`, gets `|fixedColors`.
- **A new screen that asks for trust or an exception** is an approval prompt or goes into `asksTrust`; both are drawn whole by `inFixedColors`. A report that asks before it changes something sets `Safety`, as does a `listScreen` or a single `Record` that says how freely Zest may act; a setting of that kind goes into `SaysHowFreely`, and a row of `/status` into `fixedRows`, both in `screen/domain`.
- **What isn't such an item takes no color from there:** code is `th.code`, a removed line outside a question `th.removed`.
