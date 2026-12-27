# Themes and `/reload`

A theme sets the colors of Zest's terminal UI. It changes colors only: every kind of line keeps its glyph or label (`›`, `◆`, `▶`, `↳`, `✗`, `!`), so the UI reads the same without color, with `NO_COLOR=1` or in a monochrome terminal.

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
zest: ui.theme: theme ocean: /home/me/.config/zest/themes/ocean.json: colors.rule is missing; zest config set ui.theme default goes back to the default theme
```

It doesn't fall back to the default, so a mistake in a theme is seen at once rather than hidden behind the default colors. `zest config check` loads the theme the same way and fails with the same message, and `zest config set ui.theme <name>` refuses such a theme, naming the file and the problem, and writes nothing. `zest --print` doesn't use themes and never reads one.

## In a session

```text
/theme           pick a theme from the built-in ones and each theme file, with its appearance or its problem
/theme <name>    switch to that theme at once
/reload          read config.toml and the theme it names again
```

The picker selects the current theme and names the folder theme files go in; Up and Down move, Enter chooses and Esc closes it. A choice, or `/theme <name>`, saves the theme as `ui.theme` in `config.toml` for new sessions, as `/settings` does, or keeps it for this session only when you pick `this session only` in the question a changed theme asks ([Session-only or saved](commands.md#session-only-or-saved)). `/theme <name>` takes only a name the picker lists and refuses any other at once, naming the themes that can be used. A theme that can't be used leaves the current one in place and says why. A new theme colors everything Zest draws from then on; lines already on screen and in the terminal's scrollback keep the colors they were drawn with until the window's width changes, when Zest prints the conversation again in the current theme.

When the themes folder can't be read, such as when `themes` is a file, the `/theme` picker and `/theme` with more than one name say why each time, and the `/` list says it once when it suggests Theme.

## The format

A theme is one JSON object with exactly these keys:

```json
{
  "schema_version": 1,
  "name": "ocean",
  "appearance": "dark",
  "colors": {
    "accent": "#7FD4C1",
    "user": "#F4A65D",
    "assistant": "#E9D86A",
    "command": "#7FC8E6",
    "muted": "#8E9187",
    "success": "#93D69A",
    "warning": "#F2C14E",
    "error": "#EF7A6E",
    "rule": "#43473D"
  }
}
```

| Key | Value |
|---|---|
| `schema_version` | `1` |
| `name` | The file's name without `.json`: `ocean` for `ocean.json` |
| `appearance` | `dark` or `light`: the terminal background the colors are made for. Zest shows it in `/theme`'s list; a theme file's colors are used whatever the terminal's background is |
| `colors` | All nine colors below, each `#RGB` or `#RRGGBB` (hex digits in either case) |

| Color | Used for |
|---|---|
| `accent` | The `Zest` header, the model and a chosen effort in the status line, command names in `/help`, the selected row of a list, the activity indicator, headings and keywords in code in the model's answers |
| `user` | The `›` before your prompts, function, class and other names in code in the model's answers |
| `assistant` | The `◆` before the model's replies |
| `command` | Commands and edits waiting for approval or shown as they run (`▶`), allowlist entries, inline code and code blocks in the model's answers |
| `muted` | Labels, hints, command output, the input's placeholder and `autopilot off`; in the model's answers, list markers, the `│` of block quotes, link addresses and comments in code |
| `success` | A command that exited 0, lines an edit adds, strings and added lines in code in the model's answers |
| `warning` | Notices (`!`), stops, `autopilot on` and a context window 80% full or more in the status line, numbers in code in the model's answers |
| `error` | Denials, errors and failed results (`✗`), removed lines in code in the model's answers |
| `rule` | Horizontal rules and separators, horizontal rules in the model's answers |

Zest refuses a theme, naming the problem, when:

- a key is unknown (`"font"`, `"colors.link"`), repeated, has the wrong type, or is missing;
- `schema_version` isn't `1`, `appearance` isn't `dark` or `light`, or `name` isn't the file's name;
- a color isn't `#RGB` or `#RRGGBB`, such as `"red"` or `"#12345"`;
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

`/reload` reads `config.toml` and the theme `ui.theme` names, both in full and strictly, as at startup. If either can't be used, nothing changes, and Zest says why. Otherwise each changed setting applies at the time below, and Zest lists the changed settings under the time they apply:

| When | Settings |
|---|---|
| applied now | the theme (`ui.theme`, or a changed theme file), `ui.notify` ([Desktop notifications](config.md#desktop-notifications)), `ui.settings_scope` ([Session-only or saved](commands.md#session-only-or-saved)), `ui.verbosity`, `ui.context_usage`, `ui.suggestions`, `ui.highlight_code`, `ui.paste_chip_lines`, `ui.paste_chip_chars`, `ui.commands_key` and `ui.resumed_messages` (which then shapes the next session you resume) |
| from the next request | `permissions.allow`, `permissions.deny`, `permissions.ask`, `permissions.allow_mcp_tools`, `permissions.allow_extension_tools`, `agent.max_turns`, `agent.max_tool_calls`, `agent.max_run_cost_usd`, `model.max_output_tokens` |
| with `/new` | `model.id`, `provider.name` (with the new provider's own settings), a change between the ChatGPT plan and an API key (`provider.openai.key_source`, with the provider's other settings and `explore.model`), `shell.executable`, `shell.timeout_seconds`, `shell.max_output_bytes`, `shell.watch_notice_seconds`, `shell.watch_repeat_seconds`, `read.max_lines`, `read.max_line_chars`, the [hooks](hooks.md) (`[[hooks]]`, listed as `hooks`), the [command tools](command-tools.md) (`[[tools]]`, listed as `tools`) and the [extensions](extensions.md) (`[[extensions]]`, listed as `extensions`) |
| when you switch to that provider | the settings under `[provider.<name>]` of a provider the session doesn't use |
| when Zest starts again | every other setting, such as `context.compact_at_tokens`, `sessions.retention_days`, `mcp.servers`, `ui.prompt_history` and the running provider's settings, `max_retries` included |

The system prompt and the tools of a session never change during it: the shell's and the read tool's settings are part of the tool descriptions and the system prompt, so they wait for `/new`, as a reloaded `model.id` does; `/model` switches the model from the next request instead. Hooks and command tools are set up when a session opens, so a changed list leaves the session you're in as it was: the session `/new` opens runs the new hooks and offers the new tools, and a session you `/resume` runs the new hooks and offers the tools it was created with ([command tools](command-tools.md)). With `--clean`, hooks and command tools stay off, so `/reload` doesn't list them. `/reload` also undoes a `/theme <name>`, since it applies the theme the config names. A `--model` flag keeps its model for every session of that run of Zest, whatever `model.id` says.

A theme, notification setting, verbosity, spending limit or model you chose for this session only stays, and when the file now names another one, `/reload` says so under `kept for this session only:`, such as `theme probe (the file says ocean)`, instead of `nothing changed`.

`/reload` isn't accepted while a run is active: like every command of Zest but `/permissions`, `/prompts` and `/queue`, it stays in the input box with a hint until the run ends.
