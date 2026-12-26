# internal/adapters

Adapters connect the core to the outside world: the model provider, the shell, files, the journal, the terminal. Third-party modules live here and in `cmd/`, never in the core.

## Categories

Each folder directly under `internal/adapters/` is a category, such as `providers/`, `shells/` or `loggers/`, and each implementation is a subfolder: `providers/anthropic/`, `shells/local/`. A category is one component in `.go-arch-lint.yml` that covers everything below it, so a new implementation in an existing category needs no lint change. The one exception to a folder each is `providers/responses/`: every service that speaks OpenAI's Responses format is one file there with a `Service` value, and the shared files ask that value and never name a service. A field of `Service` exists only while two services differ in it.

## Rules

- An adapter imports the core, never another adapter. When one adapter needs another's work, the core gets a port for it and `cmd/` wires the two.
- Shared code needs a component of its own, never a move into the core, since go-arch-lint refuses imports between the packages of one component. [Shared packages](#shared-packages) lists them; each imports only the standard library, except `providers/wire`, which also uses the conversation domain and the contracts.
- Each adapter asserts its port at compile time: `var _ ports.Provider = (*Adapter)(nil)`.
- Adapters own every wire format. They decode model output with `encoding/json/v2` and reject unknown fields, duplicate keys and invalid UTF-8; never `encoding/json` v1 for anything the model wrote.
- A provider adapter keeps its vendor's specifics to itself: caching, beta headers, API versions, retries and prices never reach the core. Of the effort the core knows only the level's name and the message it starts from, since the conversation keeps both; how a provider asks for it stays in the adapter.
- A loop that sends a request again with something turned off ends as soon as that thing is already off, and returns the server's error.
- `cmd/` constructs each adapter and wires it in with one line in the file for its concern.
- A process number is Zest's only until its process is collected; after that the system can give it, and with it an empty group's number, to any program. So whatever keeps one to signal a group stops what is left of the group as soon as its first process is collected, then forgets the number (`tools/mcp`'s `group`, the shell runner's `leftBehind`); a number read back from a journal is signalled only while its start time still matches (`shells/local`'s `Inspector`). For a single process use `os.Process`, which refuses a signal once it is collected.
- Every child process Zest starts must be one the process cleanup knows about. Commands start only through `shells/local`, which tracks them. Start any other helper with `os/exec` and no `Setsid`, so it stays in Zest's own session. On Linux Zest is a child subreaper, and it kills every child outside its session that isn't a live local shell or in a live shell's session or process group (SHL-04), so a helper started with `Setsid` elsewhere is killed as a leftover. A child in a session no local shell started, such as a program that detached itself with `setsid`, is spared while any background shell runs, and killed once none does or when Zest force-quits.

## Shared packages

| Package | Component | Use it for |
|---|---|---|
| `tools/toolinput` | `tool-input` | The strict decoder every tool adapter uses for its input, with the same error wording |
| `providers/wire` | `provider-wire` | What every provider adapter does the same way: the time and size limits of a request, the wait before a retry, the trace, the summary Zest asks for itself at a compaction, the tokens of a prompt no API counted, and the words for a request that was cut off. How an API's stream is read stays with its adapter |
| `contain` | `contain` | The path checks the shell, file, classifier and read adapters and `cmd/zest` share: whether a path is inside a folder, by name, by name in any letter case or by file identity, and a path with its symbolic links resolved |
| `hide` | `hide` | Replacing Zest's API keys in a stream or a whole text before the shell, read, search and MCP adapters cut it |
| `procgroup` | `process-group` | Ending a process group for the shell and MCP adapters, and saying whether one is still there |
| `browserlogin` | `browser-login` | What every sign-in through a browser needs: waiting on 127.0.0.1 for the browser's answer, and opening the browser. The MCP adapter and `cmd/zest` use it |
| `privatefile` | `private-file` | Reading a file that holds secrets only when it is a regular file of the user's that nobody else can read, for the key store, the sign-ins and the counts of the commands used, and changing one under a lock |

`hide`:

- It keeps back a trailing piece that could still become a key, and tells the skill source where to cut a file so that no key is halved. `cmd` hands it the keys from `tools/skill`, since the source may not import `hide`.
- It also finds a key that terminal escapes split, since the sanitizer joins it again. Which bytes of an escape the sanitizer removes comes from the sanitizer's own `NextInEscape` (`sanitizers/ansi/escape.go`), which `cmd` hands to each of them, so there is one set of rules.
- It keeps every unfinished match of one pass side by side, so its time grows with the length of the text and no text can hold Zest up.

`procgroup`:

- A kill waits up to half a second for the group to go and reports one that is still there, since the system accepts a signal that reached any one process of the group.
- macOS answers EPERM both for a group Zest may not signal and for one whose last process has ended but isn't collected yet, another reason to wait.
- On Linux it first collects the group's ended processes that Zest adopted as a subreaper, so they don't count as still there.

`browserlogin`:

- A login calls `Listen` with its callback path, builds its address from `RedirectURL`, waits in `Ask`, reads the answer with `Refusal`, and calls `Close`. `Ask` also opens the browser with the environment you give it and tells the `Screen` when that fails, at once, since the user is waiting. What differs between services stays with the caller: the address, state, nonce and PKCE, the exchange of the code, and the file's format.
- A callback counts only while `Ask` waits, and only with a state of the address `Ask` opened. Any other gets a 4xx page and is never kept for a later `Ask`, so neither a stray page nor a reloaded tab ends or spoils a sign-in. The address must hold a state; `Ask` refuses one without it. A refusal without a state doesn't count either, since any page can send one: `Ask` says once, in its own words and with none of the refusal's text, that one arrived and that Zest still waits.
- `Ask` returns every value the browser brought, since a service may add its own. It has compared the state, so call `Refusal`, then use the code.

`privatefile`:

- `File.Update` holds the file's lock while its function runs. Renew a token inside it, after looking at what the file holds now, so that two Zests never use one refresh token twice.
- The key store uses `Replace` and `Remove`, which take no lock: a key is replaced whole and never depends on what the file held, so a refused file, such as one others can read, can still be replaced.
