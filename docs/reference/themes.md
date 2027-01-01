# Themes and `/reload`

A theme sets the colors of Zest's terminal UI, the marks of the conversation, such as the `◆` before an answer, how the model's answers, lists and reports look, and what stands where: around the input, the folder, the model, the context, the cost, the running shells and the kept draft; in `/status` and `/context`, their rows. Every kind of line has a mark or a label, so the UI reads the same without color, with `NO_COLOR=1` or in a monochrome terminal. What a theme says about marks and places holds there too, and so do bold, italic and faint text.

## Choosing a theme

```toml
[ui]
theme = "default"
```

`ui.theme` in `config.toml` names the theme Zest uses when the UI opens. Three themes are built in, each with a dark and a light variant that Zest picks from the terminal's background:

| Theme | Colors |
|---|---|
| `default` | Zest's own colors. |
| `calm` | Softer, less saturated colors, each text color at least 4.5:1 against a black, white or near-black or near-white background (WCAG AA for text), and the rules at least 3:1. |
| `high-contrast` | Brighter colors on a dark background and darker ones on a light background, each text color at least 7:1 (WCAG AAA) and the rules at least 3:1 against the same backgrounds. |

Any other name is a file in Zest's [config folder](files.md):

```text
<config folder>/themes/<name>.json
```

The `/theme` picker names the exact folder.

Zest never reads a theme from the project: a `themes/` or `.zest/themes/` folder in the project is ignored.

When `ui.theme` names a theme that can't be used, `zest` stops before the UI opens with exit code 2 and a message naming the file and the problem, such as:

```text
zest: ui.theme: theme ocean: /home/me/.config/zest/themes/ocean.json: colors.accent must be #RGB or #RRGGBB, or "terminal" for the terminal's own color, got "red"; `zest config set ui.theme default` goes back to the default theme
```

It doesn't fall back to the default, so a mistake in a theme is seen at once rather than hidden behind the default colors. `zest config check` loads the theme the same way and fails with the same message, and `zest config set ui.theme <name>` refuses such a theme, naming the file and the problem, and writes nothing. `zest --print` doesn't use themes and never reads one.

## A theme of your own

1. **Save it** as `ocean.json` in the folder `themes` of Zest's config folder; `zest config path` prints it. [The format](#the-format) has a complete one to start from. Its `name` is the file's name without `.json`. `zest theme add <file>` does this with a file from elsewhere ([below](#a-theme-from-somebody-else)).
2. **Check it and choose it.** Note the theme you have, which `zest config get ui.theme` prints, then run `zest config set ui.theme ocean`, which refuses a theme with a mistake, says what is wrong and writes nothing.
3. **See it:** type `/reload`. In the session, `/theme ocean` does both steps at once.
4. **Take it back:** `zest config set ui.theme` with the theme you had, or `zest config unset ui.theme` when you had set none, which `zest config get` shows as `"default"`. Then delete the file, or run `zest theme remove ocean`, and type `/reload`.

## A theme from somebody else

```sh
zest theme add ./ocean.json
zest theme use ocean
```

`zest theme add` checks the file, shows a preview, says what the theme hides, such as `Theme ocean hides cost`, and copies it into your themes folder. It takes the name from the file, never replaces a theme you have unless you add `--replace`, and doesn't choose the theme; `zest theme use` does. `zest theme list` shows what you have, and `zest theme remove ocean` deletes one ([all four](commands.md#zest-theme)).

A theme is data: it can't run anything or install an extension, and it [never changes](#what-a-theme-file-never-changes) how Zest asks, warns or shows a failure. To share yours, give away the file.

## In a session

```text
/theme           pick a theme from the built-in ones and each theme file, with its appearance or its problem
/theme <name>    switch to that theme at once
/reload          read config.toml and the theme it names again
```

The picker selects the current theme and names the folder theme files go in; Up and Down move, Enter chooses and Esc closes it. A choice, or `/theme <name>`, saves the theme as `ui.theme` in `config.toml` for new sessions, as `/settings` does, or keeps it for this session only when you pick `this session only` in the question a changed theme asks ([Session-only or saved](commands.md#session-only-or-saved)). `/theme <name>` takes only a name the picker lists and refuses any other at once, naming the themes that can be used. A theme that can't be used leaves the current one in place and says why. A new theme holds for everything Zest draws from then on, and the rows around the input change at once; lines already on screen and in the terminal's scrollback keep the colors and marks they were drawn with until the window's width changes, when Zest prints the conversation again in the current theme.

When the themes folder can't be read, such as when `themes` is a file, the `/theme` picker and `/theme` with more than one name say why each time, and the `/` list says it once when it suggests Theme.

### What to ask for

Ask Zest in plain words, and it writes the theme for you. A theme holds only what differs from Zest's own look: one that changes only places needs no `colors`.

**To change one thing and keep the rest, start from the theme in use**, which `zest config get ui.theme` prints. When it is a file of yours, change that file: a new theme without its colors, marks and places loses them. A theme can't build on `calm` or `high-contrast`, so a change to one of those needs a theme of its own with colors, and the model says so before it writes one.

For example:

| You say | What goes into the theme |
|---|---|
| "put the cost on the left" | `lines.below` in full, with `cost` in the `left` of a line: start from [the default](#the-default-places) and move the name |
| "one line below the input is enough" | `lines.below` with one line that has the folder, the model, the context and the cost |
| "hide the folder" | `"hidden": ["folder"]`, and no `lines` |
| "in a small window, keep the cost longest" | `gives_way` of its line with `cost` last, and `low_window` the same way |
| "a dot before the answers" | `"marks": {"answer": {"mark": "●", "ascii": "*"}}` ([Marks](#marks)) |
| "headings in italics, without color" | `"answers": {"heading": {"role": "plain", "italic": true}}` ([Answers](#answers)) |
| "an arrow before the selected row" | `"marks": {"selected": {"mark": "→", "ascii": "+"}}` |
| "show the time first while you work" | `"order": {"work": ["work-time", "work", "work-keys"]}` ([Texts of the screen](#texts-of-the-screen)) |
| "leave the tokens out of `/status`" | `"hidden": ["status.tokens"]` ([Reports](#reports)) |
| "no tip at the start" | `"hidden": ["guide-tip"]` |
| "use my terminal's own color for code" | `"colors": {"command": "terminal"}` |
| "make the model blue" | `"colors": {"accent": "#5FAFFF"}`, which also colors what else has [that color](#what-each-color-is-for) |
| "put `autopilot on` at the right" | nothing: that is the setting [`ui.modes_place`](config.md), `zest config set ui.modes_place right` |

## The format

A theme is one JSON object. This one changes two colors, the mark of an answer and its headings, puts everything below the input on one line with the cost at the left, and hides the number of shells:

```json
{
  "schema_version": 2,
  "name": "ocean",
  "appearance": "dark",
  "colors": {
    "accent": "#7FD4C1",
    "muted": "#8FA3B0"
  },
  "marks": {
    "answer": { "mark": "●", "ascii": "*" }
  },
  "answers": {
    "heading": { "role": "from-user", "italic": true }
  },
  "lines": {
    "below": [
      {
        "left": ["cost", "folder"],
        "right": ["model", "context"],
        "rule": true,
        "gives_way": ["model:default", "folder", "context"]
      }
    ]
  },
  "hidden": ["shells"]
}
```

| Key | Value |
|---|---|
| `schema_version` | `2` |
| `name` | The file's name without `.json`: `ocean` for `ocean.json` |
| `appearance` | `dark` or `light`: the terminal background the colors are made for. Zest shows it in `/theme`'s list; a theme file's colors are used whatever the terminal's background is, except for what it [never changes](#what-a-theme-file-never-changes) |
| `colors` | Any of the nine [colors](#what-each-color-is-for), each `#RGB` or `#RRGGBB` (hex digits in either case), or `terminal`, which leaves the text in your terminal's own color. A theme never sets a background. One you leave out is that of the built-in [`default`](#the-built-in-default), dark or light as Zest picks it |
| `marks` | [The symbols](#marks) before the lines of the conversation and the selected row of a list. One you leave out is Zest's own |
| `answers` | [How the texts](#answers) of the model's answers look. What you leave out stays as Zest has it |
| `texts` | [How the other texts](#texts-of-the-screen) of the screen look: lists, reports, the start, the line that shows work, hints and waiting messages |
| `order` | [Which text comes first](#texts-of-the-screen) in the line that shows work and in a waiting message |
| `lines` | [What stands where](#lines) around the input. Left out, everything stands where the default has it |
| `reports` | [Which row stands where](#reports) in `/status` and `/context` |
| `hidden` | What to leave out: [items](#lines) around the input, such as `cost`, [rows](#reports), such as `status.tokens`, and of the start of a session `product` (the word `Zest`), `version` and `guide-tip` (the tip about `/zest`). `zest theme list` names them all |

### Marks

Each mark is an object with `mark`, the symbol, and `ascii`, the sign that takes its place in a terminal that draws such symbols two cells wide:

| Mark | Stands before | Zest's own | `ascii` |
|---|---|---|---|
| `prompt` | What you sent. The input keeps its `›` | `›` | `>` |
| `answer` | The model's answers | `◆` | `*` |
| `done` | What Zest did | `✓` | |
| `result` | How a command ended, when it went well. A line that names a tool, such as `read`, keeps `↳` | `↳` | |
| `bullet` | An item of a list in an answer | `•` | `*` |
| `quote` | Each line of a quote in an answer | `│` | `\|` |
| `line` | Makes the horizontal rules in an answer, and the line under a table's head | `─` | `-` |
| `column` | Between the columns of a table | `│` | `\|` |
| `cross` | Where a table's lines cross | `┼` | `+` |
| `selected` | The selected row of a list. In what [never changes](#what-a-theme-file-never-changes) it stays `▸` | `▸` | |

- **A mark is one symbol, one cell wide,** such as `●`, `■` or `→`: no letter, digit, space, emoji or ASCII sign, and nothing invisible.
- **`ascii` is one ASCII sign,** and no letter or digit. It has to be there when Unicode says that some terminals draw the symbol two cells wide, as for `●`; Zest says so when it is missing.
- **Zest keeps its own signs:** no mark may be one of `✗ ! ► ◇ ✎ ❖ ⊙ ◎ ⊞ ± ⚑ ↬ ┃`, or look like one, as `✘` does, and `ascii` can't be `!`, `@` or `~`. So a failure, a warning, a command or a question never looks like something else.
- **Some signs have one place,** with what looks like them: `›`, such as `❯`, and `>` as `ascii`, only for `prompt`; `✓` only for `done`; `↳`, such as `└`, only for `result`; `◆`, and `*` as `ascii`, only for `answer` and `bullet`; `▸` only for `selected`; a thin upright line, and `|`, only for `quote` and `column`.
- **`prompt`, `answer`, `done` and `result` show who says what, and `selected` what Enter chooses,** so beside its own sign each takes only one of `● ○ ◐ ■ □ ▲ ▼ ◁ ★ ✱ → ✚ ⬢ ⬟ ≡ ∴ — ♪ ☾ § ¶` or one that looks like it, such as `☆`. No two of the five may look alike, also in `ascii`: `●` and `•` are too close.

### Answers

`answers` names a text of the model's answers and what is different about it:

| Text | What it is | Zest's own |
|---|---|---|
| `heading` | A heading | `active`, bold |
| `paragraph` | A paragraph, also in a list or a quote | `plain` |
| `bullet` | The mark of a list's item | `muted` |
| `number` | The number of a list's item | `muted` |
| `quote` | The mark before a quote | `muted` |
| `break` | A horizontal rule | `rule` |
| `strong` | `**Strong**` words | `plain`, bold |
| `emphasis` | `*Emphasized*` words | `plain`, italic |
| `code` | Code inside a line | `code` |
| `code-block` | A code block, where [its colors](commands.md#the-models-answers) don't say more | `code`, indented by 2 |
| `link` | The words of a link | `plain` |
| `address` | The address behind them | `muted` |
| `table-head` | The first row of a table | `plain`, bold |
| `table` | The other rows | `plain` |
| `table-lines` | The lines of a table | `rule` |

| Key | Value |
|---|---|
| `role` | What the text is, which gives it its [color](#what-each-color-is-for): `plain` (your terminal's own), `muted`, `active` (`accent`), `good` (`success`), `from-user` (`user`), `from-model` (`assistant`), `code` (`command`) or `rule`. `warning` is only for Zest's own warnings |
| `bold`, `italic`, `faint` | `true` or `false` |
| `indent` | 0 to 8 columns. Only for a text with lines of its own: `heading`, `paragraph`, `bullet`, `quote`, `break` and `code-block` |

An [extension](extensions.md#answer) can change these looks too. What your theme says about a text here, or about its mark in `marks`, wins over it.

Code inside a line that would look like the words around it, as with `"role": "plain"`, stands in backticks. Where an `indent` would leave fewer than 20 columns, as in a narrow window or deep in a list, the text starts without it.

### Texts of the screen

`texts` names a text and what is different about it, with the same `role`, `bold`, `italic` and `faint` as in [Answers](#answers):

| Text | What it is | Zest's own |
|---|---|---|
| `product` | The word `Zest` at the start of a session | `active`, bold |
| `version` | The version behind it | `muted` |
| `work` | What Zest is doing, in the line that shows work | `plain` |
| `work-time` | How long it has taken | `muted` |
| `work-keys` | The keys that stop it | `muted` |
| `hint` | A hint above the input. A warning there stays as it is | `muted` |
| `waiting-label` | What a waiting message waits for, such as `queued` | `muted` |
| `waiting` | The message that waits | `plain` |
| `waiting-more` | How many more wait | `muted` |
| `list-title` | The title above a list, such as the provider in `/model`, and that of a group in it | `plain`, bold |
| `list-name` | The name of a row | `plain` |
| `list-value` | Its value, such as that of a setting, and the note of the selected row | `plain` |
| `list-note` | What is said about it, beside the row or under the list | `muted` |
| `list-in-use` | The words that mark the one in use | `active` |
| `list-selected` | The name of the selected row, and its mark | `active` |
| `report-title` | A title in a report, such as `/help` or `/status` | `plain`, bold |
| `report-name` | The name of a row in a report | `plain` |
| `report-value` | What the row says, and the note of the selected row where a report has one | `plain` |
| `report-note` | What is said about it, and the line under the report | `muted` |

`order` names all texts of a line, each once, in the order they should have:

| Line | Zest's own order |
|---|---|
| `work` | `["work", "work-time", "work-keys"]` |
| `waiting` | `["waiting-label", "waiting"]`. Turned round, `for this task: also look here` becomes `also look here · for this task` |

### Lines

`lines` has up to three keys. One you leave out stays as in the default, without the items you put elsewhere or hide:

| Key | Value |
|---|---|
| `above` | One to three lines above the input, from top to bottom. The last one also has `read-only` and `autopilot on` |
| `below` | Up to three lines below the input, from top to bottom |
| `low_window` | What gives way first in a window of fewer than 13 rows, where the lines above the input become one and so do those below: `above` and `below`, each a list as in `gives_way`. Left out, the lines give way one after the other, as each says |

Each line has:

| Key | Value |
|---|---|
| `left`, `center`, `right` | The names of the items that stand there, in order |
| `rule` | `true` draws a line across the window between them. Left out, there is only space |
| `gives_way` | What gives way when the window is too narrow, first to last. Those you don't name go after them, from right to left |

| Item | Shows |
|---|---|
| `folder` | The folder. It loses outer folders before it goes |
| `model` | The model, with the effort. It has two longer forms that can give way on their own: `model:default` is the `(default)` behind a model at its own effort level, `model:effort` a level you chose, such as `(high)` |
| `context` | How full the context is, when [`ui.context_usage`](config.md) shows it |
| `cost` | What the session has cost, or the run against its limit |
| `shells` | How many background shells run |
| `draft` | `draft kept`, while Zest keeps one |
| `builder` | What the [builder](builder.md#talking-while-the-builder-works) does, for how long and at what cost. `builder:step` is its long form, with more of the step than 20 characters |
| `builder-keys` | What Enter and Ctrl+C do while the builder works, and how many corrections wait for it |

A line without `rule` takes no row while none of its items has anything to show.

- **An item you neither place nor hide,** in lines you wrote, stands on the side where the default has it, on the nearest line. Zest says so once for each theme and item, so what a later release adds doesn't go missing in your theme.
- **`read-only` and `autopilot on` can't stand in a theme,** since they say how freely Zest may act. They never give way to anything else on their line, the one right above the input, and [`ui.modes_place`](config.md) moves both along it. In a window narrower than 28 columns that line cuts them with `…`, and one of 3 rows has no room for it.
- **While Zest asks you something** before it runs or changes anything, the row under the question shows the folder, the model, the context and the cost as the default does, whatever the theme hides or moves. Under a list or a panel that row leaves out what the theme hides, in Zest's own order.
- **Items that aren't Zest's** stand in a theme by their name: a [script of yours](config.md#items-of-your-own-beside-the-input) by the name in the config file, such as `branch`, and an item of an [extension](extensions.md#panel) by `<extension>/<item>`, such as `go-tools/coverage`. One you neither place nor hide stands after the folder and gives way first. A theme file never starts one.
- **A name no item has** leaves its place empty, or hides nothing, and Zest says so once for each theme and name. So a theme can name the item of an extension you don't have. An item that is only off, because its extension is turned off or didn't start, or under `--isolate`, gets no message. `zest theme add` names such items too, and adds the theme.

### Reports

`reports` says in which order the rows of `/status` and `/context` stand, as groups with an empty line between them. This moves the cost to the top of `/status`:

```json
{
  "schema_version": 2,
  "name": "money",
  "appearance": "dark",
  "reports": {
    "status": [["cost", "tokens"], ["model", "folder"]]
  },
  "hidden": ["status.session"]
}
```

| Report | Its rows, as Zest groups them |
|---|---|
| `status` | `session`, `folder`, `provider`, `model`, `explore`, `builder`, `context`, `instructions`; then `cost`, `tokens`, `cache` |
| `context` | `used`, `free`; then `system-prompt`, `tool-definitions`, `skills-list`, `instructions`, `loaded-skills`, `messages`, `other` |

- **A row you neither place nor hide** stands behind the one before it in Zest's own order, or at the end of the last group.
- **A report has one or two groups.** A row that has nothing to say, such as `builder` without a builder, is left out as before.
- **The rows `Commands` and `Edits` of `/status` can't stand in a theme,** since they say whether Zest asks first. They always stand at the end, in their own colors. Nor can any row of `/permissions`, or of what `/undo` and `/fork <n>` say before they change files.
- **A row of a list one can choose can't be hidden or moved.**

### The default places

This is where Zest puts things with no theme, written as a theme:

```json
{
  "schema_version": 2,
  "name": "default",
  "appearance": "dark",
  "lines": {
    "above": [
      {
        "left": ["builder"],
        "gives_way": ["builder"]
      },
      {
        "left": ["builder-keys"],
        "gives_way": ["builder-keys"]
      },
      {
        "center": ["draft"],
        "right": ["shells"],
        "rule": true,
        "gives_way": ["shells", "draft"]
      }
    ],
    "below": [
      {
        "left": ["folder"],
        "rule": true,
        "gives_way": ["folder"]
      },
      {
        "right": ["model", "context", "cost"],
        "gives_way": ["model:default", "context", "cost", "model:effort", "model"]
      }
    ],
    "low_window": {
      "above": ["shells", "draft", "builder:step", "builder-keys", "builder"],
      "below": ["model:default", "folder", "context", "cost", "model:effort", "model"]
    }
  }
}
```

### Themes from an older Zest

Up to 0.7.0 a theme had `"schema_version": 1`, all nine colors and nothing else. When the terminal UI opens, Zest rewrites each such file in the new format, with the same colors, keeps the old one in the folder `themes-version-1` beside `themes`, and says so once. `zest --print`, the `zest config` commands and editors rewrite nothing. A file that Zest can't use stays as it is, and `/theme` shows what is wrong with it.

### What a theme file never changes

A theme file changes nothing about what you need to read to stay safe. These always have their own marks and the colors of the built-in [`default` theme](#the-built-in-default), dark or light as Zest picks it from the terminal's background, so you can read them whatever the file says and whoever wrote it:

- a question Zest asks before something runs or changes: all of an approval prompt with its command or diff, the questions about an extension, a permission, a server or a hook in a list, and what `/undo` and `/fork <n>` say before they change files
- all of `/permissions`, the rows `Commands` and `Edits` of `/status`, and in `/settings` the rows `Autopilot`, `Autopilot asks`, `Read-only` and `Run commands in`, with what is said about them, the titles of their groups and the choices behind them
- `read-only` and `autopilot on` above the input and in the row under a prompt or a panel, and all of that row under a question
- the line that names a command, an edit, a tool or a hook that runs or ran, and the line with its result when it failed, was refused or was stopped, but not the output below it
- Zest's warnings, notices (`!`), refusals and errors (`✗`), and the gray lines Zest prints without a mark, except the tip at the start, with the commands in all of them

The built-in themes give these colors of their own: `calm` and `high-contrast` use their own colors everywhere.

### What each color is for

| Color | In a built-in theme | In a theme file |
|---|---|---|
| `accent` | The `Zest` header, the model and a chosen effort below the input, the name and the mark of the selected row in a list, the activity indicator, headings and keywords in code in the model's answers, `read-only` above the input | The same, except `read-only` and in a question |
| `user` | The `›` before your prompts, function, class and other names in code in the model's answers | The same |
| `assistant` | The `◆` before the model's replies | The same |
| `command` | Commands and edits waiting for approval or shown as they run (`►`), allowlist entries, a command you can type in one of Zest's own messages, inline code and code blocks in the model's answers | A command you can type in one of Zest's other messages, inline code and code blocks in the model's answers |
| `muted` | Labels, hints, the descriptions of a list's rows, command output, the input's placeholder, the row under a prompt or a panel and, in read-only mode, autopilot's label; in the model's answers, list markers, the `│` of block quotes, link addresses and comments in code | The same, except the row under a question, `read-only` and `autopilot on` in the row under a panel, autopilot's label above the input, the lines named above and the `↳` before a result in them |
| `success` | A command that exited 0, lines an edit adds, a finished action (`✓`), strings and added lines in code in the model's answers | The same, except in a question and a line that names a tool, such as `read` |
| `warning` | Notices (`!`), stops, `autopilot on` above the input and a context window 80% full or more below it or under a prompt or a panel, numbers in code in the model's answers | Numbers in code in the model's answers |
| `error` | Denials and errors (`✗`), failed results (behind `↳`), lines an edit removes, removed lines in `/diff` and in code in the model's answers | Removed lines in `/diff` and in code in the model's answers |
| `rule` | Horizontal rules and separators, horizontal rules in the model's answers | The same, except in a question |

### What Zest refuses

Zest refuses a theme, naming the problem and its place, when:

- a key is unknown (`"font"`, `"colors.link"`), repeated, `null`, has the wrong type, or is missing: `schema_version`, `name` and `appearance` have to be there;
- `schema_version` isn't `2`, `appearance` isn't `dark` or `light`, or `name` isn't the file's name;
- a color isn't `#RGB`, `#RRGGBB` or `terminal`, such as `"red"` or `"#12345"`;
- a key or a text in it is longer than 100 characters;
- a mark, a text or a role is unknown, or breaks a rule of [Marks](#marks) or [Answers](#answers);
- `order` names an unknown line, or not each of its texts once;
- a report or a row is unknown, a row is named twice or both placed and hidden, or a report has no group or more than two;
- a row that says how freely Zest may act is named, such as `status.commands` or `permissions.sudo`;
- a name can't be an item's, such as `"The cost"`, a form of one of Zest's own items is unknown, an item is named twice, whether placed or hidden, or gives way in a line that doesn't have it;
- `read-only` or `autopilot on` is named;
- there are more than three lines above the input or none, or more than three below it;
- the file isn't valid JSON, a cut-off file such as `{"name":` included, is larger than 64 KiB, is a symbolic link, or isn't a regular file (a folder or a FIFO, for example);
- the file's name isn't a theme name followed by `.json`, such as `Ocean.json` or `my theme.json`: the picker lists it with that problem, so it never just goes missing.

A theme name is 1 to 64 lowercase letters, digits and hyphens, starting with a letter or digit. A built-in theme's name always means that theme: a file named like one, such as `default.json` or `calm.json`, is never read.

## The built-in default

`default` has a dark and a light variant. Zest asks the terminal for its background color when the UI opens and uses the light variant on a light background, and asks again at `/theme` and `/reload`, so after a change of the terminal's colors either one takes the other variant; when the terminal doesn't answer within 250 ms, it uses the dark one.

| Color | Dark | Light |
|---|---|---|
| `accent` | `#C3E84F` | `#4F7A00` |
| `user` | `#F4A65D` | `#B4500E` |
| `assistant` | `#E9D86A` | `#8A6D00` |
| `command` | `#7FC8E6` | `#1D6A8F` |
| `muted` | `#8E9187` | `#6B6F66` |
| `success` | `#93D69A` | `#2D7A35` |
| `warning` | `#F2C14E` | `#946200` |
| `error` | `#EF7A6E` | `#B83226` |
| `rule` | `#43473D` | `#C8CBC0` |

Zest converts colors to what the terminal supports, such as its 256-color palette, and `NO_COLOR=1` turns them off.

## `/reload`

`/reload` reads `config.toml`, the theme `ui.theme` names, your [skills](skills.md), [agents](agent.md) and [instruction files](files.md#instruction-files) again and applies them to the open session, from your next message. The files are read in full and strictly, as at startup. If something can't be used, such as a wrong value, a shell that isn't bash or an extension that can't load, nothing changes, and Zest says why; Ctrl+C while it works, for example while a server starts, changes nothing either. In a session whose file was deleted while it was open, `/reload` is refused too, since Zest reads the conversation from that file; a new session from `/new` takes the changes. Otherwise Zest lists what changed under the time it applies, by the names [`/settings`](commands.md#settings) shows, such as `Command timeout` for `shell.timeout_seconds`, with the provider behind a setting of one the session doesn't use, as in `Retries (OpenAI)`:

| When | Settings |
|---|---|
| applied now | the theme (`ui.theme`, or a changed theme file), `ui.modes_place`, `ui.notify` ([Desktop notifications](config.md#desktop-notifications)), `ui.settings_scope` ([Session-only or saved](commands.md#session-only-or-saved)), `ui.verbosity`, `ui.context_usage`, `ui.suggestions`, `ui.highlight_code`, `ui.paste_chip_lines`, `ui.paste_chip_chars`, `ui.prompt_history`, `ui.most_used`, `ui.commands_key`, [`ui.keys`](config.md#your-own-keys), and `ui.resumed_messages` and `ui.resumed_lines` (which then shape the next session you resume) |
| from your next message | every setting not named in another row, such as `model.id`, `agent.max_turns`, `permissions.*` (listed as `Allow rules`, `Deny rules`, `Ask rules`, `Allowed MCP tools`, `Allowed extension tools` and `Autopilot asks`), `shell.timeout_seconds` and `web.enabled`; the [MCP servers](mcp.md#starting) (`mcp.servers`), the [hooks](hooks.md) (`[[hooks]]`, listed as `Hooks`), the [command tools](command-tools.md) (`[[tools]]`, listed as `Command tools`) and the [extensions](extensions.md) (`[[extensions]]`, listed as `Extensions`); and `Skills`, `Agents` and `Instruction files`, the project's too |
| with `/new` | `provider.name`, and `base_url`, `api_key_env` and `key_source` of the provider in use, since a conversation never goes to another address or account in the middle; with a new provider also its own settings, `explore.model` and `builder.model`. So does an API key that now comes from another place, such as a key file written since Zest started, listed as `the API key from …`. Under `--isolate`, `shell.executable` too |
| when you switch to that provider | the settings under `[provider.<name>]` of a provider the session doesn't use |
| when Zest starts again | `shell.runner`, `isolate.image`, `telemetry.*`, `sessions.retention_days` and `updates.check` |

**The conversation goes on.** What Zest sent before stays as it was, and your next message tells the model once what is new, changed or gone, as in [a session you open again](command-tools.md). A changed `shell.executable` holds for the commands after it; background shells go on, under the same numbers. What you allowed for the session stays allowed, and a command tool whose command changed asks once more.

**Modes.** The config file wins: `agent.autopilot`, `agent.read_only` or `agent.builder` changed in the file is switched in the open session too, on or off, and a line says so. One the file didn't change stays as you set it.

**MCP servers.** Only what the change needs starts or stops, as with `/new` ([Starting](mcp.md#starting)), a server that is off is tried again, and a line names the servers that are new, changed or gone. An extension that couldn't start is tried again too, and `Extensions` is listed once it starts.

With `--clean`, hooks and command tools stay off, so `/reload` doesn't list them, and it leaves the theme as it is. `/reload` also undoes a `/theme <name>`, since it applies the theme the config names. A `--model`, `--effort`, `--autopilot` or `--read-only` flag keeps its value for that run of Zest, whatever the file says.

A theme, notification setting, verbosity, spending limit, model or effort level you chose for this session only stays, and when the file now names another one, `/reload` says so under `kept for this session only:`, such as `theme probe (the file says ocean)`, instead of `nothing changed`. A model chosen that way stays with `/new` too.

What you change on one of Zest's own screens needs no `/reload`: it [applies by itself](commands.md#when-a-saved-setting-applies), and brings in nothing else that changed in the files. `/reload` is for what changed outside the open Zest: the config file edited by hand, a theme, skill or agent file, a new build of an extension, or a `zest` command in another terminal.

`/new` reads the same files, with no `/reload` before it, and lists what changed: under `applies to the new session:` what is listed above for your next message and for `/new`, and as above what applies now or waits until Zest starts again. When nothing changed it says nothing. After a change of provider the line under `new session` names it, as in `provider OpenAI · model GPT-6.2 Sol`, and a warning says so when it, or the API key source that takes it to or from the ChatGPT plan, was changed outside this Zest. When a file can't be used, or a session can't start with what they say, such as a shell that isn't bash, a provider without a key or an extension that can't load, the new session opens with the settings Zest read before, and a warning names the fault. A new provider, API address or key source then waits for a `/new` after the fault is corrected, and a line says so. When no session can start with the settings read before either, or nothing changed since, `/new` is refused. The session you leave, or stay in after a refusal or Ctrl+C, never gets the changed settings.

`/reload` isn't accepted while a run is active: it stays in the input with a line that says why, as [other commands that wait](commands.md#commands-during-a-run) do.
