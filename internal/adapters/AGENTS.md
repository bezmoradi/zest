# internal/adapters

Adapters connect the core to the outside world: the model provider, the shell, files, the journal, the terminal. Third-party modules live here and in `cmd/`, never in the core.

[`providers/`](providers/AGENTS.md) and [`tools/`](tools/AGENTS.md) have rules of their own. Read as well, when your change touches it: [keys](../../docs/rules/keys.md) for text that could hold an API key, [trust](../../docs/rules/trust.md) for approvals and text shown in a terminal, [processes](../../docs/rules/processes.md) for starting or ending a program, [sign-ins](../../docs/rules/sign-ins.md) for a sign-in or a file of secrets, [shell and screens](../../docs/rules/shell-and-screens.md) for `frontends/`, [gates](../../docs/rules/gates.md#imports) when `scripts/check-arch.sh` fails.

## Categories

Each folder directly under `internal/adapters/` is a category, such as `providers/`, `shells/` or `loggers/`, and each implementation is a subfolder: `providers/anthropic/`, `shells/local/`. A category is one component in `.go-arch-lint.yml` that covers everything below it, so a new implementation in an existing category needs no lint change.

## Rules

- An adapter imports the core, never another adapter. When one adapter needs another's work, the core gets a port for it and `cmd/` wires the two.
- Shared code needs a component of its own, never a move into the core, since go-arch-lint refuses imports between the packages of one component. [Shared packages](#shared-packages) lists them; each imports only the standard library, except `providers/wire`, which also uses the conversation domain and the contracts.
- Each adapter asserts its port at compile time: `var _ ports.Provider = (*Adapter)(nil)`.
- Adding an implementation of an existing port means a new adapter folder plus one wiring line in `cmd/zest`. If that would need a change to the core, another adapter or `.go-arch-lint.yml`, the port is wrong: fix the port first.
- Adapters own every wire format. They decode model output with `encoding/json/v2` and reject unknown fields, duplicate keys and invalid UTF-8; never `encoding/json` v1 for anything the model wrote.

## Shared packages

| Package | Component | Use it for |
|---|---|---|
| `tools/toolinput` | `tool-input` | The strict decoder every tool adapter uses for its input, with the same error wording |
| `providers/wire` | `provider-wire` | What every provider adapter does the same way: the time and size limits of a request, the wait before a retry, the trace, the summary Zest asks for itself at a compaction, the tokens of a prompt no API counted, and the words for a request that was cut off. How an API's stream is read stays with its adapter |
| `contain` | `contain` | The path checks the shell, file, classifier and read adapters and `cmd/zest` share: whether a path is inside a folder, by name, by name in any letter case or by file identity, and a path with its symbolic links resolved |
| `hide` | `hide` | Replacing Zest's API keys in a stream or a whole text before the shell, read, search and MCP adapters cut it ([keys](../../docs/rules/keys.md#the-hide-package)) |
| `procgroup` | `process-group` | Ending a process group for the shell and MCP adapters, and saying whether one is still there ([processes](../../docs/rules/processes.md#the-procgroup-package)) |
| `browserlogin` | `browser-login` | What every sign-in through a browser needs: waiting on 127.0.0.1 for the browser's answer, and opening the browser. The MCP adapter and `cmd/zest` use it ([sign-ins](../../docs/rules/sign-ins.md)) |
| `privatefile` | `private-file` | Reading a file that holds secrets only when it is a regular file of the user's that nobody else can read, for the key store, the sign-ins and the counts of the commands used, and changing one under a lock ([sign-ins](../../docs/rules/sign-ins.md#files-of-secrets)) |
