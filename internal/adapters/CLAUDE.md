# internal/adapters

Adapters connect the core to the outside world: the model provider, the shell, files, the journal, the terminal. Third-party modules live here and in `cmd/`, never in the core.

## Categories

Each folder directly under `internal/adapters/` is a category, such as `providers/`, `shells/` or `loggers/`, and each implementation is a subfolder: `providers/anthropic/`, `shells/local/`. A category is one component in `.go-arch-lint.yml` that covers everything below it, so a new implementation in an existing category needs no lint change.

## Rules

- An adapter imports the core, never another adapter. When one adapter needs another's work, the core gets a port for it and `cmd/` wires the two.
- Five packages are shared, each its own component in `.go-arch-lint.yml` that imports only the standard library: `tools/toolinput` (`tool-input`), the strict decoder every tool adapter uses for its input, with the same error wording; `providers/wire` (`provider-wire`), what every provider adapter does the same way: the `retry-after` hint, the size cap on one streamed reply, the instructions a compaction summary is asked to follow, and the words for a connection that failed; `contain` (`contain`), the path checks that the shell, file, classifier and read adapters and `cmd/zest` share: whether a path is inside a folder, by name, by name in any letter case or by file identity, and a path with its symbolic links resolved; `hide` (`hide`), which replaces Zest's API keys in a stream or a whole text before the shell, read, search and MCP adapters cut it, keeping back a trailing piece that could still become a key; and `procgroup` (`process-group`), which ends a process group for the shell and MCP adapters and says whether one is still there: macOS answers EPERM both for a group Zest may not signal and for one whose last process has ended but isn't collected yet, so a kill reports that error only if the group is still there half a second later. go-arch-lint refuses imports between the packages of one component, so shared code needs a component of its own, never a move into the core.
- Each adapter asserts its port at compile time: `var _ ports.Provider = (*Adapter)(nil)`.
- Adapters own every wire format. They decode model output with `encoding/json/v2` and reject unknown fields, duplicate keys and invalid UTF-8; never `encoding/json` v1 for anything the model wrote.
- A provider adapter keeps its vendor's specifics to itself: caching, beta headers, API versions, retries, prices and effort settings never reach the core.
- `cmd/` constructs each adapter and registers it with one line in the file for its concern.
- Every child process Zest starts must be one the process cleanup knows about. Commands start only through `shells/local`, which tracks them. Start any other helper with `os/exec` and no `Setsid`, so it stays in Zest's own session. On Linux Zest is a child subreaper, and it kills every child outside its session that isn't a live local shell or in a live shell's session or process group (SHL-04), so a helper started with `Setsid` elsewhere is killed as a leftover. A child in a session no local shell started, such as a program that detached itself with `setsid`, is spared while any background shell runs, and killed once none does or when Zest force-quits.
