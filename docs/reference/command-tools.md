# Command tools

A command tool is a tool you define in your own config file: a name, a description, named text inputs and a command. The model sees it beside the built-in tools, such as `bash` and `edit`, and can call it with values for its inputs; Zest then runs the command, with each value as one whole argument, after the same approval a `bash` call gets.

Command tools come only from your config file: `config.toml` in Zest's config folder, or the file `--config` names. Zest never reads tools from the project. None is defined by default. `zest --clean` offers none of them ([`--clean`](commands.md#zest)).

## Defining one

```toml
[[tools]]
name = "go_test"
description = "Runs the Go tests of one package and its subpackages."
command = ["go", "test", "-count=1", "{package}"]

[tools.inputs]
package = "The package pattern, such as ./internal/... or ./cmd/zest"
```

| Key | Default | Accepted values |
|---|---|---|
| `name` | none: required | 1 to 64 lowercase letters, digits, underscores and hyphens, starting with a letter. It can't be `bash`, `edit`, `read`, `search`, `skill`, `toolbox`, `explore`, `shell_output`, `shell_stop`, `shell_watch`, `notes`, `ask_user`, `build`, `build_diff`, `build_message` or `build_report`, the names of Zest's own tools, even while the feature that adds one is off, nor, while `web.enabled` is true, `web_search` or `web_fetch`, the provider's [web tools](web.md) (Zest refuses the file naming the clash; set `web.enabled = false` to use the name), it can't start with `x_`, which Zest keeps for [extension tools](extensions.md#tool), named `x_<extension>__<tool>`, and it can't hold a double underscore (`__`), which Zest keeps for MCP tools, named `<server>__<tool>`. Each tool's name must differ from the others' |
| `description` | none: required | What the tool does and when to use it, for the model. Not empty |
| `command` | none: required | The program and its arguments as an array of strings; a program that is empty or only spaces is refused. An argument that is exactly `{name}` is replaced by the value of the input `name`; the program itself can't be an input, and an input can't be part of a longer argument, such as `"--pkg={package}"` with an input `package`. Other words in braces in a longer argument are plain text, such as `"{print}"` in `"awk '{print}'"`, so Zest doesn't notice a mistyped input there. A command given as one string is refused: Zest never runs a command tool through a shell |
| `inputs` | none | A table of input names (1 to 64 lowercase letters, digits and underscores, starting with a letter) and their descriptions. Every input is a required string, and every input must be used in `command` |
| `timeout_seconds` | unset: [`shell.timeout_seconds`](config.md) | How long a call of this tool may run before Zest stops it, 1 to 86400 seconds, shorter or longer than other commands |

Strict loading refuses, with exit code 2 and a message naming the entry, a tools entry with an unknown key, a name that breaks the rules above, an empty description, an argument that is exactly `{name}` for an input that isn't declared, a declared input inside a longer argument, an input declared but unused, a command that is empty or a string, or a `timeout_seconds` out of its range.

`zest config set tools.go_test.timeout_seconds 600` gives the tool `go_test` 10 minutes, and `zest config unset tools.go_test.timeout_seconds` goes back to `shell.timeout_seconds`. Command tools in [`/settings`](commands.md#settings) does the same. All need the tool written as a `[[tools]]` table, as `zest config add` writes it.

A time limit you change in `/settings` [applies by itself](commands.md#when-a-saved-setting-applies). Zest otherwise reads the tools when a session starts, so a change to them holds in the open session after `/reload`, in the next one (`/new`) and in one you open again. [A line after the next run](commands.md#when-something-new-waits-for-reload) names a changed tool.

## A tool with a script

An input is always one whole argument, so a command that builds an argument from an input, or needs more than one program, goes into a script. This one lists the commits since a tag, a branch or another commit:

```sh
#!/bin/sh
git rev-parse --verify --quiet "$1^{commit}" >/dev/null || {
  echo "no tag, branch or commit named $1" >&2
  exit 1
}
git log --oneline "$1..HEAD"
```

1. **Save it** as `commits-since` in the folder `scripts` of [Zest's config folder](../guides/what-to-use.md#where-its-script-goes), such as `/home/me/.config/zest/scripts/commits-since`, and make it executable with `chmod +x`.
2. **Try it** by hand in a project, with a name it has and one it doesn't: `/home/me/.config/zest/scripts/commits-since main`. `zest config check` doesn't look whether a command tool's program is there.
3. **Add it.** An entry with a mistake is refused with the reason, and nothing is written:

   ```sh
   zest config add tools '{name = "commits_since", description = "Lists the commits since a tag, a branch or another commit. Use it for release notes.", command = ["/home/me/.config/zest/scripts/commits-since", "{start}"], inputs = {start = "The tag, branch or commit to start from, such as v1.4.0"}}'
   ```

4. **Use it:** type `/reload`, then ask for something that needs it. A call asks as the command would.
5. **Take it back:** `zest config remove tools commits_since`, delete the script, and type `/reload`.

With `--isolate` a tool can't reach this script: [what to do then](../guides/what-to-use.md#with---isolate).

## What the model sees

Each command tool is a tool with your name and description, followed by a note that it asks for approval as a `bash` call does and runs without a shell, so each input is one whole argument, and with the output cap a `bash` call has and the tool's timeout. Its input schema is an object whose properties are your inputs, each a string with its description, all required, and no others.

A session you open again, with `--resume`, `--continue`, `/sessions` or `/fork`, has the tools there are now: the next message tells the model which ones are new, changed or gone, those of extensions included, names the [MCP servers](mcp.md) that came, changed or went, and a call to one that is gone is rejected as an unknown tool.

When a tool's command, your description of it or its inputs differ from those of the last call you let run in that session, or from the first the session knew when none ran, a notice says so when the session opens, and its next call asks you, also under `--isolate` or an allowlist entry. Under autopilot the call runs, and a line says that the tool changed. Once you allowed it, later calls follow the usual rules, also after you exit and open the session again. In builder mode the builder's call asks too, and one answer counts for the main conversation and the builder.

## Running a call

1. Zest checks the call's input: a JSON object of at most 1 MiB with exactly the declared inputs, each a string without a NUL character.
2. It builds the argument list: each `{name}` argument becomes that input's value, unchanged, whatever spaces, quotes or shell characters it holds.
3. The call is approved as a `bash` call is, as a `command` action whose command is the argument list written as one line, each argument quoted for a POSIX shell where needed: `go test -count=1 ./internal/...`, or `grep 'two words' a.txt`. The prompt shows that line, and the allowlist, *always allow*, autopilot, `--isolate` and [`before_tool` hooks](hooks.md) treat it as they treat that command typed into `bash`, except that [the tool's own program may lie in Zest's folder](autopilot.md#what-still-stops-it). A script there that changes to its own folder can reach your config file without naming it, so don't let one write to a path the model gives.
4. Zest runs the program with those arguments directly, not through a shell, in the session root, with the environment (`AGENT=zest` and `ZEST=1` among it, see [the environment of the commands Zest runs](commands.md#the-environment-of-the-commands-zest-runs)), timeout (the tool's own `timeout_seconds`, else `shell.timeout_seconds`) and output cap (`shell.max_output_bytes`) of a `bash` call. A program that doesn't exist or can't start gives a `failed` result that says so and names the program.
5. The model gets the exit code, stdout and stderr, capped and sanitized as a `bash` result is.

The journal, `--output jsonl` and the session show a command tool call as a command, with the tool's name in `tool`.

## Under `--isolate`

With `--isolate`, or `shell.runner = "container"`, a command tool call runs in a new container without asking, as a `bash` call does ([Container isolation](isolation.md)). The program must exist in the image.
