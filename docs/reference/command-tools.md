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
| `name` | none: required | 1 to 64 lowercase letters, digits, underscores and hyphens, starting with a letter. It can't be `bash`, `edit`, `read`, `search`, `skill`, `toolbox`, `explore`, `shell_output`, `shell_stop`, `shell_watch`, `notes`, `build`, `build_diff` or `build_report`, the names of Zest's own tools, even while the feature that adds one is off, nor, while `web.enabled` is true, `web_search` or `web_fetch`, the provider's [web tools](web.md) (Zest refuses the file naming the clash; set `web.enabled = false` to use the name), it can't start with `x_`, which Zest keeps for [extension tools](extensions.md#tool), named `x_<extension>__<tool>`, and it can't hold a double underscore (`__`), which Zest keeps for MCP tools, named `<server>__<tool>`. Each tool's name must differ from the others' |
| `description` | none: required | What the tool does and when to use it, for the model. Not empty |
| `command` | none: required | The program and its arguments as an array of strings; a program that is empty or only spaces is refused. An argument that is exactly `{name}` is replaced by the value of the input `name`; the program itself can't be an input, and an input can't be part of a longer argument, such as `"--pkg={package}"`. A command given as one string is refused: Zest never runs a command tool through a shell |
| `inputs` | none | A table of input names (1 to 64 lowercase letters, digits and underscores, starting with a letter) and their descriptions. Every input is a required string, and every input must be used in `command` |

Strict loading refuses, with exit code 2 and a message naming the entry, a tools entry with an unknown key, a name that breaks the rules above, an empty description, an input used in the command that isn't declared, an input declared but unused, or a command that is empty or a string. Zest reads the tools when a session starts; after a change to them, `/reload` reads the file again, lists `tools` under what waits for `/new`, and the next session (`/new`) offers the new tools.

## What the model sees

Each command tool is a tool with your name and description, followed by a note that it asks for approval as a `bash` call does and runs without a shell, so each input is one whole argument, and with the output cap and timeout a `bash` call has. Its input schema is an object whose properties are your inputs, each a string with its description, all required, and no others.

Zest records the tool list in the session when the session is created, so a resumed session sends the same tools. When a tool's command, your description of it or its inputs changed in the config since then, a notice says so when the session opens, and its first call asks you, also under autopilot, `--isolate` or an allowlist entry, since the model still has the old description; once you allowed it, later calls in that session follow the usual rules. In builder mode the builder's call asks too, and one answer counts for the main conversation and the builder. A tool removed since then is still in the list, and a call to it is rejected as an unknown tool; one notice names every tool that is gone, those of extensions, MCP servers and skills included, and another every tool of an extension that was pinned to another build since.

## Running a call

1. Zest checks the call's input: a JSON object of at most 1 MiB with exactly the declared inputs, each a string without a NUL character.
2. It builds the argument list: each `{name}` argument becomes that input's value, unchanged, whatever spaces, quotes or shell characters it holds.
3. The call is approved as a `bash` call is, as a `command` action whose command is the argument list written as one line, each argument quoted for a POSIX shell where needed: `go test -count=1 ./internal/...`, or `grep 'two words' a.txt`. The prompt shows that line, and the allowlist, *always allow*, autopilot, `--isolate` and [`before_tool` hooks](hooks.md) treat it as they treat that command typed into `bash`.
4. Zest runs the program with those arguments directly, not through a shell, in the session root, with the environment (`AGENT=zest` and `ZEST=1` among it, see [the environment of the commands Zest runs](commands.md#the-environment-of-the-commands-zest-runs)), timeout (`shell.timeout_seconds`) and output cap (`shell.max_output_bytes`) of a `bash` call. A program that doesn't exist or can't start gives a `failed` result that says so and names the program.
5. The model gets the exit code, stdout and stderr, capped and sanitized as a `bash` result is.

The journal, `--output jsonl` and the session show a command tool call as a command, with the tool's name in `tool`.

## Under `--isolate`

With `--isolate`, or `shell.runner = "container"`, a command tool call runs in a new container without asking, as a `bash` call does ([Container isolation](isolation.md)). The program must exist in the image.
