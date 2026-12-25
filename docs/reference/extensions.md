# Extensions

An extension is a WebAssembly module you install to shape what Zest does: filter what the model reads from a tool (`output_filter`), check a command or an edit before it runs (`command_check`, `edit_check`), or add tools the model can call (`tool`). Zest runs it inside its own process with the [wazero](https://wazero.io) interpreter, in a sandbox whose memory and time are capped, and it reaches files, the network or commands only through the doors you allowed when you installed it.

This release installs, checks, lists and loads extensions, and runs their filters, checks and tools during a session ([what each kind does](#what-each-kind-does)), with every door below ([what the doors give](#what-the-doors-give)), for every kind: a tool of an extension that holds a door is offered like any other.

## Trust

**An extension's output reaches the model as if it were the tool's output, so an extension can steer the model. An extension with doors acts on your machine as you.** With `exec` it runs commands as you, and such a command can read any file you can, Zest's own key file included, and on Linux Zest's environment: that is an accepted risk, since a command an extension runs is a command like any other. With `files.write` it changes your files, with `http` it sends your data to the hosts you allowed, with `net.connect` it talks to any server you allowed over any protocol, and with `net.listen` it accepts connections, from other computers too when it may listen on every address. A host name you allow reaches whatever address it leads to, including this computer, your local network and a cloud machine's metadata service. Zest shows the doors once, when you install an extension, and again when you pin a new build. **Install only extensions you trust.**

What Zest still guarantees: an extension can't reach Zest's own memory or code; it gets only the doors you confirmed, checked at every load; a `files` door never reaches Zest's config and state folders, the key file or `/proc`, `/sys` and `/dev`; an `env` door never reads the API key variables, the telemetry header variables or a `ZEST_*` variable; and a module whose bytes changed since you pinned it is refused.

Extensions come only from your [config file](config.md) or the file `--config` names, never from the project, and `zest --clean` loads none.

## Installing one

```sh
zest extension add ./go-tools.wasm --filter bash,read --command-check bash
```

`zest extension add <path>` loads the module, asks it to describe itself, and checks the answer against what you set it up for: one or more of `--filter <tools>`, `--command-check <tools>`, `--edit-check` and `--tool`, each a kind the module must declare. It then lists the doors the module asks for, in plain words, and asks once for all of them:

```text
go-tools asks for:
  read files in the project
  send HTTP requests to api.github.com (and to whatever address that name leads to, including this computer and your local network)
  run commands as you, which can read anything you can, Zest's key file included; those that would ask under autopilot, such as git push, still ask
Allow all of these? [y/N]
```

`y` appends an `[[extensions]]` entry whose `grants` are exactly those doors; anything else writes nothing and exits 2 with `doors not confirmed`. A terminal shows each door wrapped between words, its further lines indented under the first. There is no partial grant: an extension gets every door it asks for or isn't installed. Without a terminal, such as in a script, give each door with `--grant <door>`; the flags must name exactly the doors the module asks for, or nothing is written and Zest names the missing or extra door. A module that asks for no door is added without a question.

`--name <name>` sets the entry's name (default: the file's name without `.wasm`): 1 to 32 lowercase letters, digits and hyphens, starting with a letter.

Without `--copy`, the entry points at your file by its absolute path, and Zest notes when that file is in the session's folder or a git work tree, where a build or the model's commands can replace it. A replaced file is refused at the next load by its pin, but `--copy` avoids that: Zest writes the exact bytes it checked and hashed to `<config folder>/extensions/<name>.wasm` (folder 0700, file 0600), the entry points there, and Zest never touches your file again. `--copy` refuses when that path already exists. The copy is written under the config file's lock before the entry, and removed again if the config file can't be written.

Every change applies from the next session: a new Zest, or in the one running `/new` after a change made in the `/extensions` panel, or `/reload` then `/new` after one made with `zest extension` or by editing the file. `/reload` lists `extensions` under what waits for `/new` when an entry changed or one couldn't start, and `/new` loads them again, showing why one can't start; the session already open keeps the extensions it started with. Zest releases the compiled module of an entry that changed or went once no running request uses it.

## Managing extensions

| Command | What it does |
|---|---|
| `zest extension add <path> <kinds> [--name <name>] [--copy] [--grant <door>]...` | Check, confirm and add a module, as above |
| `zest extension pin <name> [--copy <path>] [--grant <door>]... [--yes]` | Trust a new build: load the entry's module as it is now, or with `--copy <path>` the file at that path, show the pinned and new hash, the module's path and modification time and every door it asks for, new ones marked `(new)` before their words, and ask, even when no door is new, since a new build is new code. Without a terminal, `--yes` confirms the new build and each door it asks for still needs its `--grant <door>`; with either missing, nothing is written, Zest exits 2 and one message names every flag needed and every `--grant` to leave out. In a terminal `--yes` and `--grant` are refused, since Zest asks there. `y` writes the new `sha256` and `grants`; with `--copy` the new bytes replace Zest's copy, and are put back if the config file can't be written. The same hash says `already pinned`, asks nothing and needs no flag, unless the module declares a door that `grants` lacks: then it shows the doors and asks as for a new build, and without a terminal each door needs its `--grant` but no `--yes`. `--copy` on an entry that points at your own file is refused |
| `zest extension off <name>` | Set `enabled = false`: the extension acts as if it weren't installed, and its module isn't read |
| `zest extension on <name>` | Load and check the module against its pin and grants, then turn it on; a changed file or a door not granted is refused, pointing at `pin` |
| `zest extension clear <name>` | Empty the entry's `state` folder and keep the extension: the entry, its pin, grants and on or off setting stay as they are, and the module isn't loaded, so it works on an entry that is off or whose file changed. It deletes everything in the folder without following links, keeps the empty folder (0700), sets the count to 0 and prints `Cleared go-tools: 12.4 MiB deleted.`, or `go-tools has no data; nothing was deleted.` when the folder is missing or empty. A session running the extension holds the folder; `clear` waits up to 10 s for it, then exits 1 with `go-tools is running; try again`, deleting nothing |
| `zest extension remove <name>` | Delete the entry, its `state` folder with the count and lock files beside it (waiting for running sessions as `clear` does), and Zest's copy of the module when the entry uses one; never your own file. It says what it deleted |
| `zest extension list` | Each entry's name, on or off, kinds and tools, doors, module path (marked when it is Zest's copy), short hash, `file changed since pinned`, `file missing` or why the module doesn't load, and `data`: the `state` folder's size as its cap counts it, such as `12.4 MiB`, `4.0 KiB` below 1 MiB, `256 MiB (full)` or `empty`, or `-` when there is no folder. `list` counts the folder again, so the size includes files written into it by other programs. `doors` are the ones the extension gets; a grant the module doesn't declare is under `unused` instead. To tell them apart, `list` loads each module that is on; for an entry that is off, or whose module doesn't load, `doors` shows the `grants` as written |

In the session, `/extensions` lists the same entries as `list` but without their data sizes, with the config file's path, and opens a panel under the list at once: `Add an extension`, then each entry with on or off, `copy` for Zest's copy, `unavailable in this session` when it is on but couldn't start, `file changed since pinned` or `file missing`, and its data size, `data counting` until Zest has counted the entry's state folder. The printed list leaves the data size out because it can't change once printed, and counting a large folder takes a while. It loads no module either: `unused` shows for a module this Zest has already loaded, and any other entry shows its `grants` as written. For an extension that couldn't start in the open session, the list also gives the reason: `on, but unavailable in this session: it didn't answer describe: …`. When the window is too short for every entry, a line under them says how many are hidden, such as `↑ 2 more · ↓ 3 more`. Enter on an entry offers `Turn off` or `Turn on`, `Re-pin`, `Clear data` (only once its folder is counted and holds something), `Remove` and `Back`. `Add an extension` asks for the module's path (relative to the session's folder, or starting with `~/`), then offers a `Copy into Zest's folder` checkbox, off by default (the CLI's `--copy`; Space or Enter checks and unchecks a box), then the name, filled in with the file's name without `.wasm`, then a checkbox for each kind the module declares, then the tools, separated by commas: for `output_filter` any tools, such as `bash,read`, and for `command_check` only `bash` and your command tools. Tool names an entry can't have are refused there, with what you typed kept for correcting. `Re-pin` of an entry that uses Zest's copy asks for the new build's path (`pin --copy <path>`); of one that uses your own file, it loads that file again. Before `Add` or `Re-pin` writes anything, the panel shows the doors (and for `Re-pin` both hashes) in the CLI's words and asks `Allow all of these?`, or for a module that asks for no doors `Add it?` or `Trust this build?`, with `no, change nothing` preselected; `zest extension pin` in a terminal asks the same. When the doors don't fit the window, the panel shows them from the top with `lines 1-9 of 31 · scroll to the end to say yes`; ↑, ↓, PgUp, PgDn, Home and End scroll them, and the yes answer appears only once you reached the end. When you make the window wider or narrower before that, the lines wrap anew and the list starts over from the top. `Clear data` and `Remove` say what they delete and ask `Clear <name>'s data?` or `Remove <name>?`, also with `no, change nothing` preselected. Each action runs the same code as the matching `zest extension` command and prints its messages; a refusal shows the CLI's reason. Changes are written to the config file at once and apply from the next session. Esc goes back, and closes the panel from the list; while an action works, Esc stops a `clear` or `remove` waiting for a running session.

Exit codes: 0 done, 2 refused or not confirmed with nothing written, 1 when the config file couldn't be written or, for `clear` and `remove`, the state folder couldn't be emptied (the message names the file and how much is left). `zest config set`, `add` and `remove` refuse the `extensions` key and point here.

When the model runs `zest extension`, every subcommand asks, also under autopilot and through a wrapper such as `env` or a shell such as `bash -c`, with `zest extension always asks`, and the prompt offers only `y` and `n` ([commands that always ask](commands.md#commands-that-always-ask)); with `--print` and nobody to ask, it doesn't run and Zest exits 3. An allowlist entry you write in the config file yourself, such as `{ prefix = ["zest", "extension"] }`, lets it run without asking; Zest never offers one at a prompt. A command that hides the name gets past this: a renamed copy of `zest`, a script or `make` target that runs it, or an interpreter writing the config file directly. Under [`--isolate`](isolation.md) the container can't reach your config.

## The config entry

`zest extension add` writes the entry; you may also write or edit it by hand, and a `grants` list you wrote counts as confirmed.

```toml
[[extensions]]
name = "go-tools"
module = "/home/me/src/go-tools/go-tools.wasm"
sha256 = "9f2c…64 lowercase hex digits…"
grants = ["files.read:{project}", "http:api.github.com", "exec"]
output_filter = { tools = ["bash", "read"] }
command_check = { tools = ["bash"] }
```

| Key | Meaning |
|---|---|
| `name` | Required. 1 to 32 lowercase letters, digits and hyphens, starting with a letter; unique |
| `module` | Required. The absolute path of the module: a regular file you (or root) own, that other users can't write, in a folder other users can't write. The file's or folder's group counts as other users, since on a Mac every local user is in the group `staff`, except a group with the same number as its owner, the private group that many Linux systems give each user |
| `sha256` | Required. The module's SHA-256, 64 lowercase hex digits: the pin |
| `grants` | The doors you allowed (below); default `[]`. Must cover every door the module declares. A door listed here that the module doesn't declare opens nothing, and each start warns about it |
| `enabled` | `false` turns the extension off; default `true` |
| `output_filter` | `{ tools = [...] }`: the tools whose results it filters. Each tool must belong to a source the module declares: `bash` and command tools are `command`, `shell_output` and `shell_stop` are `background`, `read`, `search`, `skill` and `explore` are their own, and an MCP tool, named `<server>__<tool>` as the toolbox names it, is `mcp`. A call through the toolbox is filtered under that MCP tool's own name, so `toolbox` names no tool to filter: list `<server>__<tool>` instead. Any other tool is refused |
| `command_check` | `{ tools = [...] }`: `bash` or command tools whose commands it checks |
| `edit_check` | `{}` |
| `tool` | `{}`: offer the module's tools |

At least one of the last four is required, and each must be a kind the module declares.

## Doors

A door string names what the extension may reach. `<folder>` is `{project}` (the session's folder), `~` or `~/<path>`, or an absolute path, with no `..`, no glob and no control character. `<host>` is a lowercase name (`api.github.com`), `*.example.com` for its subdomains, or a literal IP address (`192.0.2.7`, `[2001:db8::7]`), never a port, a path or a scheme.

| Door | What `add` says it allows |
|---|---|
| `files.read:<folder>` | read files in the folder |
| `files.write:<folder>` | read and change files in the folder |
| `http:<host>`, `http:*` | send HTTP requests to the host (and, for a name, to whatever address it leads to), or to any server |
| `net.connect:<host>`, `net.connect:*` | open network connections (TCP, UDP, TLS) to the host, or to any server |
| `net.listen:<address>`, `net.listen:*` | listen for network connections on that local address (`127.0.0.1` reads "on this computer only"), or from other computers on every address |
| `exec` | run commands as you; commands that would ask under autopilot, such as `git push`, still ask |
| `env:<NAME>` | read one environment variable |
| `state` | keep its own files between calls |
| `model` | send its own requests to the AI through Zest |
| `user` | show you messages and ask you questions |
| `clock` | read the real clock and wait |
| `random` | use real random numbers |

`net.listen` takes only a literal IP address or `*`, since a name could lead to an address you didn't see.

Refused at every load when the module declares it, even when granted: a `files` folder that is or lies inside Zest's config or state folder, the key file's folder, the `--config` file's folder, `/proc`, `/sys` or `/dev`; for an extension with `state`, a `files` folder that is `/state`, inside it, or `/`; two `files` doors on one folder or one inside the other, such as `files.read:{project}` with `files.write:{project}` (`files.write` reads too, so declare one); and `env:` of a variable Zest keeps from the programs it starts. When the refusal depends on where the session runs, such as `files.write:~` with `files.read:{project}` in a project under your home folder, the extension is unavailable for that session with a warning naming the grants and the folder, and Zest starts; the same entry works in a session started elsewhere.

### What the doors give

Each request starts with only what the doors that the module declares and you granted open; without a door the instance gets what `describe` gets (below).

- `env:<NAME>`: the variable's value from Zest's own environment when the session started; absent when it was unset. Only granted variables are there, never one Zest keeps from the programs it starts.
- `clock`: the real wall clock and monotonic clock, and a sleep that takes real time. Sleeping counts against the extension's `timeout_seconds`, so a sleep past it ends the run as `timed_out` when the time is up. Without `clock`, the clock is fake (it starts at 2022-01-01 and moves 1 ms per reading) and a sleep returns at once and moves the clock on by its length.
- `random`: the operating system's random source. Without it, random bytes come from a fixed seed, the same in every run.
- `files.read:<folder>` and `files.write:<folder>`: the folder, mounted through WASI at its own path, so `/home/me/notes` is `/home/me/notes` to the extension too (`{project}` at the session's folder). Zest opens the folder once, when the first session that grants it starts; a later session in the same process, such as another editor session over `zest acp`, reuses it only while the folder's path still leads to that same folder, and when a link on the path was re-pointed or the folder replaced since, the extension is unavailable for that session with a warning until Zest restarts. Every path the extension opens is walked from there one name at a time, without following a link in one step: a relative link is followed the same way, at most 40 of them, while an absolute link, or one that goes above the granted folder, answers "permission denied". Zest's config, state and key file folders, the `--config` file's folder, `/proc`, `/sys` and `/dev`, and anything on a `proc`, `sysfs` or `devfs` file system, are "not found" wherever they sit under the grant, and listing a folder leaves them out. Opening a file with more than one hard link, or anything that isn't a file or a folder (a FIFO, a device, a socket), answers "permission denied" and leaves it untouched, even an open that would truncate it; listing a folder that holds one works. Creating a hard link is refused. A general input/output error (WASI's `io`) can also mean that the disk is full, here and in `state`: the WebAssembly runtime Zest uses has no code of its own for a full disk. `files.read` refuses every change as a read-only file system. With `files.write`, a create, write, rename, delete or folder change of a protected path asks first, naming the extension, exactly when the `edit` tool's change of that path would: under autopilot, what autopilot still asks for an edit (`.git/hooks` and `.git/config` of any repository, a settings file in your home folder, Zest's own folders, a secret-looking name such as `.env`, also as the old name of a rename); with autopilot off, all of those and every other protected path in the project (`.git`, `Makefile`, `.github/workflows` and the rest of the edit tool's list), so turning autopilot off never lets a change through unasked. A read-only file is the exception, since the extension writes files itself: a write to one fails with "permission denied", as a shell's does, instead of asking, also when its path is protected, and so does a change in a folder you can't write; and a rename onto one replaces it, as `mv -f` does. A `n`, or nobody to answer, fails that change with "permission denied", records it refused, and fails it again without asking for the rest of the request. Under `--isolate` only `{project}` folders are mounted, and what isolation keeps read-only in the container (every `.git`, its hooks and the config files its settings name) is read-only through the door too.
- `state`: the extension's own folder, `<state folder>/extensions/<name>` (mode 0700, made when a session first starts it), mounted through WASI at `/state`, read and write, kept across calls, sessions and projects, so what it keeps from one project it can show in another. Each entry has its own, also two entries of the same module. Using it never asks and isn't recorded, it stays writable in read-only mode, in explore helpers, `/review` and builder mode, and Zest never deletes anything in it by itself, at any age or size; only `zest extension clear` and `remove` do. The folder holds at most 256 MiB, counted as every regular file's size, holes included, plus 4 KiB for every file, folder and link, so many empty files fill it too. The count is kept in `<name>.usage` beside the folder, shared by every Zest process under a lock, and counted again by walking the folder once per process at the extension's first request, which also takes in files other programs, such as the extension's own `exec` commands, wrote there; that walk doesn't count against the request's timeout. A write, a create or a growing write that would pass the cap fails and changes nothing; reads, deletes and shrinking still work, so the extension can make room. The extension sees WASI's `io` error, not `nospc`, which the WebAssembly runtime Zest uses can't send. The first time it happens in a request the transcript shows `⚑ go-tools: storage full (256 MiB); run zest extension clear go-tools to empty it`, and the journal and JSONL get an `extension_io` record with `door` `state` and `error` `nospc`; the request fails only if the extension then fails. While it runs, the extension holds a shared lock on `<name>.lock`, which `clear` and `remove` take exclusively. After a re-pin that drops `state`, the folder stays until `clear` or `remove`.
- `model` (`zest.model`): one side request to the AI through the session's provider and model, with the extension's own system text and messages and no tools; it isn't added to any conversation, and the extension never sees the API key. At most 20 calls per request. Its cost counts in the session's cost and against the run's spending limit (`agent.max_run_cost_usd`): once the run has reached it, the call answers `limit` and sends nothing. The time it takes counts against the request's timeout, and Ctrl+C cancels it. Each call is a `usage` record with `purpose` `extension` in the JSONL output and an `extension_io` record with its tokens and cost; the transcript shows `⚑ go-tools asked the model: 812 input and 9 output tokens, $0.00`.
- `user` (`zest.user`): `show` puts a line in the session, `⚑ go-tools: …` (the text's first line); `ask` asks you a question, with up to 9 choices or for a free-text answer of at most 4 KiB. The terminal UI draws it as *Question from the extension go-tools*, with the choices numbered: a number answers, or for free text you type the answer and press Enter; it never takes the `y` and `n` of an approval, so an extension can't pass a question off as one. With `--print` and a terminal it is a line prompt, `Question from the extension go-tools: …`, with the choices numbered `1` to `9` and answered by number, or a line of free text. `zest acp` asks through the editor's permission dialog, one option per choice, titled `Question from the extension go-tools: …`; a free-text question there, `--print` without a terminal or in the terminal's background, explore helpers and `/review`'s reviewer and adjudicators answer `no_user` at once. Esc answers `cancelled` and lets the run go on; Ctrl+C stops the run, and the question answers `cancelled`. Waiting for your answer doesn't count against the request's timeout. Each `show` and `ask` is a recorded operation with an `extension_io` record of `op` `show` or `ask`, its `text` and, for an answered question, the `answer`; the session shows `⚑ go-tools asked: Which workspace? → staging`.
- `exec` (`zest.exec`): runs a command without a shell, as `bash` runs one, in the same environment. First your `before_tool` hooks whose `tools` is empty or names `bash` see it as a `bash` call, with an `extension` field naming the entry ([hooks](hooks.md)); one that fails makes the door answer `denied` with its reason, and the command doesn't run. No `command_check` runs for it, and no `after_tool` hook. Then the approval decides it, behind the deny list: an allowlist entry that matches lets it run; anything autopilot would ask about if the same line came as `bash`, run in the `cwd` folder as after a `cd` to it (the always-ask list, `permissions.ask`, autopilot's holds such as a write to a settings file in your home folder) asks, whether autopilot is on or off, with the same reason, which starts with `asks:` while it is off and `autopilot asks:` while it is on; everything else runs without asking. The prompt is a command's prompt with the line `asked by the extension <name> (a filter on bash)` (or `a check on …`), followed by `, to run in <cwd>` when the command runs in a folder other than the session root. Such a prompt stands only for the command: it neither uses nor drops an *allow these* answer you gave for the call a check runs on, so that call still runs without asking again. With nobody to answer, such as `--print` without a terminal, the door answers `denied` with "needs your answer, and nobody can answer". Hooks and waiting for your answer don't count against the extension's `timeout_seconds`; the command itself does.
- `http:<host>` (`zest.http`): one HTTP or HTTPS request, with any method, to a granted host, also after each redirect (at most 5). Before it's compared with the grants, a host is lowercased, one trailing dot is dropped and an IPv4-mapped IPv6 address is read as IPv4; a name with a non-ASCII letter (use its `xn--` form) or an IPv6 address with a zone is `bad_request`. Certificates are always verified, and `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` apply. Bodies are at most 16 MiB each way, headers at most 64 KiB.
- `net.connect:<host>` and `net.listen:<address>` (`zest.net`): raw TCP and UDP sockets that live in Zest behind numbered handles, never as WASI file descriptors, so a language's own socket library doesn't work on them. `connect`'s host is normalized as for `http` and compared with the `net.connect` grants as written, before any lookup: a name against names, an IP address against IP grants, `*` against all; a granted name reaches whatever address it resolves to. `listen` takes a literal IP address that equals a `net.listen` grant, or any with `*`. Handles count from 1 and aren't reused within a request; at most 64 are open at once. `timeout_ms` (0 to 600,000) defaults to and is capped at what is left of the request's time; `0` answers at once. A `read` or `accept` that times out leaves its handle usable; a `connect`, `write` or `tls_upgrade` that times out closes its handle. Client TLS needs TLS 1.2 or later and always verifies the certificate, against `ca_pem` when given; there is no proxy. A UDP `connect` makes a connected socket; a listening UDP socket answers with `to` only an address that wrote to it in this request or one a `net.connect` grant of its IP or `*` covers. It remembers the first 1,000 addresses that wrote to it; datagrams of later ones still arrive, but only a `net.connect` grant lets the extension answer them. A `read` or `write` moves at most 1 MiB, a datagram at most 65,507 bytes. Ctrl+C ends a waiting call as `cancelled`; Esc doesn't. When the request ends, Zest closes every handle still open, listeners first, each recorded as ended at `request_end`.

In read-only mode, in explore helpers and `/review`, and in the main conversation in builder mode, `files.write` is a read-only file system and `exec` answers `read_only`, and so do `http` and `net` for a tool the model calls in read-only mode; filters and checks keep `http` and `net`.

### Host functions

A host function takes one JSON object in the extension's memory and returns the length of its answer, which `zest.result` copies into a buffer the extension allocates; a pointer outside its memory, a short buffer or `zest.result` with nothing pending traps. The request is decoded strictly: an unknown or misspelled field, a duplicate key or a value of the wrong type is `bad_request`. The answer is `{"ok":{…}}` or `{"error":{"code":"…","message":"…"}}`, with noise fields like every Zest object. The codes are `bad_request`, `too_large`, `timed_out`, `cancelled`, `denied`, `read_only`, `limit`, `not_in_describe` and `failed`. A request makes at most 1,000 recorded operations; the next answers `limit` and does nothing. Each command, HTTP request, `connect`, `listen`, `accept`, model call, `show`, `ask` and refusal counts as one. A `read` or `write` on an open handle doesn't, nor does `tls_upgrade`, `close_write` or `close`: the handle's one record holds its totals. File operations don't count either.

```json
{"argv":["go","test","./..."],"cwd":".","stdin":"","timeout_seconds":300,"max_output_bytes":1048576}
{"ok":{"exit_code":1,"stdout":"…","stderr":"…","stdout_omitted_bytes":0,"stderr_omitted_bytes":0,"duration_ms":4120}}
{"method":"POST","url":"https://api.github.com/repos/o/r/issues","headers":[["Accept","application/json"]],"body_base64":"eyJ0aXRsZSI6Ii4uLiJ9","timeout_seconds":20}
{"ok":{"status":201,"headers":[["Content-Type","application/json"]],"body_base64":"…","url":"https://api.github.com/…"}}
```

| Function | Request | Answer |
|---|---|---|
| `zest.exec` | `argv` (required, no shell; for one, `["bash","-c","…"]`), `cwd` (relative to the session root and inside it, default `.`; a symbolic link on the way is followed, and a folder it leads to outside the session root is `bad_request`; the folder that runs is the one you approved: Zest checks it again from the session root, one folder at a time and without following links, just before the command starts, and when a part of it became a symbolic link or stopped being a folder since, the door answers `failed` with `its working folder <cwd> changed after it was approved` and nothing runs), `stdin`, `timeout_seconds` (1 to 600, default and cap what is left of the request's time), `max_output_bytes` (1 to 16 MiB, default 1 MiB; each stream keeps its head and tail within it) | `exit_code` (-1 when a signal ended the command), `stdout`, `stderr` (API keys replaced, invalid UTF-8 replaced), `stdout_omitted_bytes`, `stderr_omitted_bytes`, `duration_ms`; `timed_out` when the command outlived its time, and its process group is stopped |
| `zest.http` | `method` (required, an HTTP token of at most 32 characters, such as `GET`) and `url` (required), `headers` (a list of `[name, value]`), `body_base64`, `timeout_seconds` (as for `exec`) | `status`, `headers` (sorted by name), `body_base64`, `url` (after redirects); `denied` for a host or redirect not granted, `too_large`, `timed_out`, `failed` (DNS, connection, TLS) |
| `zest.net` | `op` (required) and its fields: `connect`: `protocol` (`tcp` or `udp`), `host`, `port`, `tls` (`server_name`, `ca_pem`, `alpn`), `timeout_ms`; `listen`: `protocol`, `address`, `port` (0 for any free one), `tls` (`certificate_pem`, `key_pem`, `alpn`); `accept`: `handle`, `timeout_ms`; `read`: `handle`, `max_bytes` (1 to 1 MiB), `timeout_ms`; `write`: `handle`, `data_base64`, `to` (on a listening UDP socket only), `timeout_ms`; `tls_upgrade`: `handle`, `tls`, `timeout_ms`; `close_write` and `close`: `handle` | `connect`, `listen` and `accept`: `handle`, `protocol`, `local`, `remote` (the address reached), `tls` (`version`, `server_name`, `alpn`); `read`: `data_base64`, with `eof` on TCP, `truncated` on UDP and `from` on a listening UDP socket; `write`: `bytes`; `denied` for a host, address or `to` not granted, `limit` for a 65th handle, `too_large`, `timed_out`, `cancelled`, `failed` |
| `zest.user` | `op` `show` with `text`, or `op` `ask` with `question` and `choices` (1 to 9; left out for free text); the text, the question and each choice at most 2 KiB (`too_large`), with some text on its first line, which is all that is shown | `{}` for `show`; `answer` (the chosen choice, or the text typed) for `ask`, or `no_user` when nobody can answer, `cancelled` on Esc or Ctrl+C |
| `zest.model` | `messages` (required: 1 or more, each `role` and `text`, alternating `user` and `assistant` and starting with `user`), `system`, `max_tokens` (required, 1 to 16,384); the system and texts at most 1 MiB together (`too_large`) | `text` (with Zest's key hidden), `stop` (`finished`, `output_limit`, `context_limit`, `refused` or `other`, the same for every provider), `input_tokens`, `output_tokens` |

## When a session starts

Zest loads every extension that is on, in this order, each step only after the one before passed:

1. The entry's keys; the module file, opened without following a final link and without blocking, so a FIFO path can't hang the start; its SHA-256 against the pin.
2. Zest's own reading of the module's bytes against the shape rules and limits below.
3. Compiling, at most 10 seconds, one module at a time. Zest gives up on a module that takes longer and goes on with the next one; that compile goes on in the background until it ends, since it can't be stopped.
4. `describe`, in the closed environment, with 512 MiB of memory, 10 seconds and an answer of at most 4 MiB.
5. The answer's checks: revisions, resources, kinds, tools and doors; every `zest` import belongs to a declared door; every declared door is granted; the module's starting memory fits its `memory_mib`; the folders and variables of the declared doors.

A wrong entry or module refuses the start with exit code 2, naming the extension and the problem, before anything is sent. The message ends with how to go on without it: `zest extension off <name>`, or `--clean` for one start (`zest acp` has no `--clean`, so there it names only the first). When the entry is in the file `--config` names, it also says to add that `--config` to the `zest extension` command. A module whose bytes changed says so with both hashes and its modification time:

```text
zest: extension go-tools: /home/me/src/go-tools/go-tools.wasm changed since it was pinned (pinned 9f2c…, now 41ab…, modified 2026-12-19 10:14). If you rebuilt it, run zest extension pin go-tools; if you didn't, something else changed it. To start without it, run zest extension off go-tools, or start once with --clean
```

A module that takes longer than 10 seconds to compile, or whose `describe` traps, runs out of memory, exits with another code than 0 or doesn't finish in time, doesn't stop Zest: the session starts with a warning that the extension is unavailable and why. An unavailable extension is still respected: its filters withhold every result they cover and its checks block every call they cover, with the reason `not_started`, and its tools aren't offered, until you fix it and start a new session.

[`zest config check`](config.md#zest-config) loads the extensions the same way, except for the checks that depend on the session's folder, and exits 2 for both kinds of problem, naming the extension.

## What each kind does

Zest compiles each module once per process and starts a fresh instance for every request, at most 4 at a time, with the memory, time and input size its `describe` declared. A request that runs out of time is stopped at its `timeout_seconds`, also in pure computation.

### `output_filter`

A filter runs right after the call of a tool its entry names, before anything else reads the result: before the `after_tool` hooks, the journal and the model. It covers the main conversation, the builder and the explore helpers, never `/review`'s reviewer and adjudicators, which get raw output. It runs only for a call that ran and produced a result; a `read` of an image passes unchanged. It never covers `edit`, `web_search`, `web_fetch`, `notes`, `shell_watch`, the toolbox's `list`, `search` and `open`, or extension tools; an entry that names one is refused at load.

It reads the tool's own text before Zest's sanitizer, with every configured API key replaced and invalid UTF-8 replaced as Go's `strings.ToValidUTF8` does, and nothing else changed: for `bash` and command tools every byte the command printed, as `stdout` and `stderr` streams; for `read` the lines it selected, without line numbers or footer, or a folder's entries; for `shell_output` and `shell_stop` the shell's new output; for `search` each match's path, line and text, or the files a name search found; for `skill` the file's text; for an MCP tool its text, and each content block apart; for `explore` the helper's answer. A stream longer than the filter's share of its `max_input_bytes` (shared evenly between the request's streams, 4 MiB at most) comes as its head and tail with the number of bytes left out; for it, Zest captures up to that much of each command stream, more than the tool's own cap.

It answers `keep`, and the model gets exactly what it would have got without the filter, or `replace` with the new text, at most the tool's own cap (`shell.max_output_bytes` for commands and MCP tools, 64 KiB for `read`, `search`, `skill` and `explore`, 32 KiB for `shell_output` and `shell_stop`). Zest keeps its own lines around a replacement, the exit code and status for a command, the state line for a background shell, a header naming the path and lines for a read, the footer of a search and of an `explore` answer, and an MCP tool's error flag, and adds the filtered line:

```text
exit code: 1
stdout:
--- FAIL: TestB (0.00s)
stderr: empty
Filtered by the extension go-test-failures (1,310,720 → 24 bytes).
```

You see `⚑ filtered by go-test-failures: 1,310,720 → 24 bytes · original: <path>`. Filters on one tool run in config order, each reading the one before's replacement. Each that replaced shows a line of its own with the bytes it read and answered; only the first one's names the original, since the next ones read a replacement. The model gets one filtered line that names them all, with the sizes of the original and of the last replacement.

**The original is yours, not the model's.** For every call a filter ran on, the unfiltered result is kept in `<state folder>/originals/<session ID>/<call ID>.txt` (folder 0700, file 0600, at most 32 MiB), and deleted with the session; its path shows only where you look (the session, `--print`'s stderr, the journal and `--output jsonl`). Nothing of such a call goes to the session's saved-output folder, and the model gets no saved-output line, even when the output was cut. If the original can't be saved, the call fails with `original_not_saved`, so the model never gets a filtered result you can't compare with its original. `read` and `search` refuse the originals, as they refuse all of Zest's own folders; an edit there asks, and a command that names one always asks, under autopilot and whatever your allowlist holds ([Commands that always ask](commands.md#commands-that-always-ask), which also says which commands reach an original unasked); an extension's `exec` door asks for it like any command.

**A filter that fails withholds the result.** A trap, a non-zero exit, a timeout, running out of memory, more than 8 × the tool's cap (at least 1 MiB) on stdout, a malformed answer, a replacement over the cap or the extension's own `error`: the chain stops, and the model gets `Withheld: the call ran, but the filter go-test-failures failed (timed_out: timed out after 30 s), so its result isn't shown. Don't run it again to see the result.`, with none of the output. You see `⚑ the filter go-test-failures failed: …`. A command you stop with Ctrl+C, or one whose leftover processes couldn't be stopped, still goes through its filters; one stopped by Ctrl+C is withheld as `cancelled`, since the filter can't run once the turn is stopped, so its output never reaches the model unfiltered.

### `command_check` and `edit_check`

A check sees a call after `Prepare` and the `before_tool` hooks, before the approval decision: `command_check` the `bash` and command tool calls its entry names, with the command `line`, the `args` of a command tool, `background`, `root` and `autopilot`; `edit_check` every edit, with its `path`, `location` (`inside`, `outside`, `protected`), `create`, `old_text` and `new_text`, and for an edit inside the project its `diff` and the whole file `after` it, as streams. Checks apply in every conversation, `/review`'s reviewer and adjudicators and the builder included; checks of one kind run in config order.

It answers `pass`; `warn` with a one-line `message`, shown as `⚑ go-guard warns: <message>`, never as Zest's own line: as a line inside the call's approval prompt when the call asks, or on the call's line when it doesn't, and the call goes on to its usual approval; or `block` with a one-line `reason`: the call doesn't run, the decision's source is `extension`, and the model gets `Not run (denied): the extension go-guard blocked this call, so it never ran. Its reason: <reason>`. The first block stops the checks after it. A check can never approve a call, skip a prompt or change what runs.

A check that fails in any way blocks the call: `Not run (denied): the check go-guard failed (timed_out: timed out after 30 s), so this call never ran.`

### `tool`

Each tool the module declares is offered to the model as `x_<entry>__<tool>`, with the declared description and input schema, in the main conversation and the builder, and in read-only mode; never to explore helpers or `/review`'s reviewer and adjudicators. In builder mode, a tool whose extension holds `exec`, `files.write`, `http` or a `net` door goes to the builder only. A command tool may not take a name starting with `x_`. The model's input must be one JSON object of at most 1 MiB, with no repeated member and valid UTF-8; it reaches the extension as sent, with every configured API key replaced. The answer's `text`, at most 64 KiB, reaches the model sanitized and with every key replaced, as an error result when `is_error` is true. A tool that fails after it started, for whatever reason, may already have acted through a door. So when its extension holds `exec`, `files.write`, `http` or a `net` door that is open in the conversation, the call is recorded with an unknown outcome, and the same call asks again even under autopilot, also after the session is resumed.

A tool of an extension that holds none of the asking doors (`exec`, `files.write`, `http`, `net.connect`, `net.listen`, `env`) open in the conversation, and no `files` grant reaching outside the project, runs without asking, also without a terminal, and counts in the `ran without asking` line as `an extension with no asking door`; the decision's source is `extension-tool`. A tool whose extension holds an asking door asks like a command, *Call this extension tool?* showing the tool, its input and the doors, and autopilot runs it; `a` at that prompt always allows the tool: Zest saves `{ tool = "x_<entry>__<tool>", sha256 = "…" }` in `permissions.allow_extension_tools` ([config](config.md)), and the tool then runs without asking, with the decision's source `allowlist`, while the extension's module keeps that SHA-256; after a new build the prompt says the extension changed and `a` saves the new SHA-256; under autopilot the call runs, and a line says once in a session that the extension changed. One whose extension holds a `files` grant reaching outside the project asks before every call, `y` or `n` only, as `read` does outside the project, also when the tool is in `permissions.allow_extension_tools`. Under `--isolate` only `{project}` folders are mounted, so a `files` grant outside the project counts for neither. With nobody to answer, such as `--print` without a terminal and autopilot off, the call isn't run. In read-only mode a tool's `exec`, `files.write`, `http` and `net` doors are closed. Whatever the call's own answer, an open of a secret-looking file (`.env`, `*.pem`, anything under `.ssh` and the rest of [read](read.md)'s list) by a tool asks first, *Read this file?* naming the extension and the path, `y` or `n` only, in every mode; a `n`, or nobody to answer, fails that open with "permission denied" and a refused record, and the same path fails again without asking for the rest of the request. Filters and checks open such files without asking. A tool that fails in any way shows `⚑ the tool jq of the extension json-tools failed: …` and fails its call: `the tool jq of the extension json-tools failed (exit_code: …), so it has no result`.

A resumed session sends the tools its journal holds; a call to the tool of an entry that is off, removed or unavailable since, or that the current build no longer declares, is refused as an unknown tool and the extension doesn't run.

### Failures and records

A task in which an extension holding `files.write` or `exec` runs, as a tool, a filter or a check, counts as a task that changes files: Zest snapshots the project before the extension's first run in the task, if no command or edit did already, so [`/undo`](commands.md#undo) takes back what the extension changed in the project. What it changed outside the project, its `state` folder and its network traffic aren't undone.

The reasons a run fails are `exit_code`, `trap`, `timed_out`, `out_of_memory`, `output_too_large`, `bad_output`, `too_long`, `error`, `not_started`, `cancelled` and `original_not_saved`. Text an extension chose (a message, a reason, its first line of stderr) is cut to its first line and 200 characters, with API keys replaced, and sanitized on screen and for the model. Every run is recorded as an `extension_run` record in the [journal](journal.md) and in [`--output jsonl`](jsonl.md), before the call's `hook_run` records.

Every door use is an `extension_io` record there too: the entry, the request's kind and call, the door, and for `exec` the argv, `cwd`, exit code, duration and the approval's source (`extension-exec`, `allowlist`, `user`, `hook`, `deny-rule` and so on), for `http` the method, the URL without its query string or user name and password, the status, the bytes sent and received and the address reached, and for the `files` doors one record per run with the files it read, created, changed (setting a file's times counts as a change), renamed and deleted (at most 1,000 paths, then a count); a refused use has its `error` and `message`, and a refused file change its `path`. Records never hold the value of a variable an `env` grant names, when it is 8 bytes or longer: it shows as `[env:GITHUB_TOKEN]`. Every string an extension chose is cut to 1 KiB, marked with `…` and its full length, and a record stays within 8 KiB: an `argv` that would pass it ends with `… (<n> more arguments)`, and file paths that would pass it are counted in `more`. The session shows a line for each use, such as `⚑ go-tools ran: go test ./... (exit 1, 4.1 s)` `⚑ go-tools → POST api.github.com (201)` or `⚑ go-tools changed 3 files`, at most 20 per request, then `⚑ go-tools: 312 more operations in this request (see the journal)`; refusals of the same door and target come at the request's end as one line with a count, such as `⚑ go-tools was refused http GET evil.example (the host evil.example isn't granted) ×57`; a refused file shows its path relative to the project when it is inside it, and a target too long for the line's 200 characters loses its start, not the reason, keeping at least its last 60 characters.

## Writing an extension

An extension is a WASI preview 1 **command** module, and the ABI between it and Zest is ABI 1, revision 0.

| Rule | Detail |
|---|---|
| Format | A WebAssembly 2.0 core module: the MVP plus sign extension, non-trapping float-to-int, multi-value, bulk memory, reference types and fixed-width SIMD. Components, threads, exceptions, tail calls, GC and memory64 are refused |
| Command | Exports `_start` of type `() -> ()` and no `_initialize`. A reactor, such as Go's `-buildmode=c-shared`, is refused: build a command module |
| Memory | Defines exactly one memory, exported as `memory`; imports no memory, table or global |
| Marker | Exports exactly one function `zest_abi_1`, of type `() -> ()`, which Zest never calls. A module built for another ABI is refused with what to do |
| Imports | Only functions: from `wasi_snapshot_preview1`, with the names and types WASI preview 1 gives them, and from `zest`: `result`, `http`, `net`, `exec`, `model` and `user`, each `(i32, i32) -> i32`. `zest.result` needs no door; each other one needs its door declared (`zest.net` either `net` door) |

Zest reads the module's bytes itself before compiling, comparing every declared count with the bytes left, and refuses a module past any of these limits, naming it:

| Declaration | Limit |
|---|---|
| File | 16 MiB |
| Code section | 8 MiB |
| One function body | 1 MiB |
| Types | 10,000, with at most 1,000 parameters and 1,000 results each |
| Imports | 1,000 |
| Functions, imported and defined | 100,000 |
| Tables | 4, with at most 100,000 entries together (a table's larger limit; its starting size when it has no maximum) |
| Globals, exports, element segments | 10,000 each; at most 100,000 element entries together |
| Data segments | 100,000 |
| Locals | 2,000 in one function; 1,000,000 in all |
| The `name` section | no more function names than functions; at most 2,000 local names per function |
| Starting memory | 8,192 pages (512 MiB), and no more than the module's `memory_mib` |

### `describe`

Each load starts the module with one argument, `zest-extension`, and writes one line of JSON to its stdin:

```json
{"abi":1,"revision":0,"request":"describe","describe":{"_5f0c9a3e":7},"_1a2b3c4d":"x"}
```

Every object Zest sends carries one key made of `_` and 8 hex digits with a small random value, so decode tolerantly: ignore keys you don't know. The module answers with one JSON object on stdout and exits 0:

```json
{"abi":1,"describe":{
  "built_revision":0,
  "min_revision":0,
  "resources":{"memory_mib":64,"timeout_seconds":30,"max_input_bytes":1048576},
  "kinds":{"output_filter":{"sources":["command","read"]},"command_check":{}},
  "doors":["files.read:{project}","exec"]
}}
```

Zest decodes the answer strictly: an unknown key, a duplicate key, a missing field or `null` refuses the module, except that `kinds` skips a kind it doesn't know. `built_revision` is the revision you wrote against and `min_revision` the lowest one the extension needs; `memory_mib` is 16 to 512, `timeout_seconds` 1 to 600 and `max_input_bytes` 65,536 to 4,194,304. `kinds.tool.tools` holds 1 to 32 tools, each with a `name` of 1 to 24 lowercase letters, digits and `_` (starting with a letter, without `__`), a `description` of 1 byte to 8 KiB and an `input_schema` object of at most 64 KiB whose `type` is `"object"`. `doors` lists door strings, `[]` for none. An answer `{"abi":1,"error":{"message":"..."}}` refuses the module and shows the message.

`describe` runs with no door, whatever is granted: no folder, an empty environment, a fake clock and a fixed random source, and every `zest` host function answers `{"error":{"code":"not_in_describe",…}}`. So it gives the same answer at `add`, at every start and at `pin`.

### Requests

Every other request has the same envelope, with the session's ID and the payload under the key `request` names; each runs in a fresh instance with the resources `describe` declared. Long text is a stream: `{"head":…,"tail":…,"omitted_bytes":…,"total_bytes":…}`, with all of it in `head` when it fits.

```json
{"abi":1,"revision":0,"request":"output_filter","session_id":"20261219-101500-1a2b3c4d","output_filter":{"tool":"bash","call_id":"toolu_01","source":"command","max_output_bytes":65536,"root":"/work/proj","command":{"line":"go test ./...","status":"completed","exit_code":1,"stdout":{…},"stderr":{…}}}}
{"abi":1,"output_filter":{"action":"replace","command":{"stdout":"--- FAIL: TestB (0.00s)\n","stderr":""}}}
```

| Request | Payload | Answer |
|---|---|---|
| `output_filter` | `tool`, `call_id`, `source`, `max_output_bytes`, `root`, and under the source's key: for `command`, `line`, `status` (`completed` or `timed_out`), `exit_code` (absent when a signal ended it), `signal` (when one did), `stdout` and `stderr`; for `background`, `shell_id`, `line`, `state` (`running` or `ended`), `exit_code` (absent while it runs or when a signal ended it), `signal` (when one did), `output` and `left_out_bytes`; for `read`, `path`, `first_line`, `last_line`, `total_lines` (absent when unknown) and `text`; for `search`, `path`, `pattern`, `name`, `matches` (each `path`, `line`, `text`), `files` (the files shown) and `complete` (whether nothing was left out); for `skill`, `skill`, `file` and `text`; for `mcp`, `server`, `name`, `arguments` (the JSON text the model sent), `is_error`, `blocks` (each `kind`, `text` for the server's own text or `other` for Zest's stand-in for media and links, and `text`) and `text`; for `explore`, `helper`, `question` and `answer` | `{"action":"keep"}`, or `{"action":"replace","command":{"stdout":…,"stderr":…}}`, `{"action":"replace","background":{"output":…}}`, `{"action":"replace","explore":{"answer":…}}`, or for `read`, `search`, `skill` and `mcp` `{"action":"replace","<source>":{"text":…}}` |
| `command_check` | `tool`, `call_id`, `line`, `args` (for a command tool), `background`, `root`, `autopilot` | `{"action":"pass"}`, `{"action":"warn","message":…}` or `{"action":"block","reason":…}`; a message or reason is 1 to 500 bytes on one line |
| `edit_check` | `call_id`, `path`, `location`, `create`, `old_text`, `new_text`, `diff` (when Zest read the file before asking), `after` (for a file inside the project), `root` | as `command_check` |
| `tool` | `name`, `call_id`, `input` (the model's object, as sent), `max_output_bytes`, `root` | `{"text":…,"is_error":false}` |

The answer is `{"abi":1,"<request>":{…}}` or `{"abi":1,"error":{"message":"…"}}`, decoded strictly; whitespace around it is allowed and nothing else. Stdout holds at most 8 times `max_output_bytes`, and at least 1 MiB.

### Toolchains

- **Go** (1.24 or later): `GOOS=wasip1 GOARCH=wasm go build`, with `//go:wasmexport zest_abi_1` on an empty function and `//go:wasmimport zest <name>` on the host functions you use. Not `-buildmode=c-shared`.
- **Rust**: target `wasm32-wasip1`, a `#[no_mangle] pub extern "C" fn zest_abi_1() {}`, and `-C link-arg=--export=zest_abi_1` in `RUSTFLAGS`, since a binary crate doesn't export it otherwise; imports with `#[link(wasm_import_module = "zest")]`.
- **TinyGo**: `-target=wasip1` with the same directives as Go; call each `//go:wasmimport` function directly, since TinyGo can't use one as a value. TinyGo puts about 670 locals in one runtime function, inside the 2,000 limit.
- **C**: wasi-sdk with `--target=wasm32-wasip1`, `__attribute__((export_name("zest_abi_1")))` and `__attribute__((import_module("zest")))`.

A guest that does TLS itself needs the `clock` door for certificate times, and should hold `random`.

### An example

A complete extension in Go, a `command_check` that blocks `terraform apply`. In an empty folder, save this as `main.go`:

```go
package main

import (
    "bufio"
    "encoding/json"
    "fmt"
    "os"
    "strings"
)

const describe = `{"abi":1,"describe":{"built_revision":0,"min_revision":0,` +
    `"resources":{"memory_mib":64,"timeout_seconds":10,"max_input_bytes":1048576},` +
    `"kinds":{"command_check":{}},"doors":[]}}`

type request struct {
    Request      string `json:"request"`
    CommandCheck struct {
        Line string `json:"line"`
    } `json:"command_check"`
}

//go:wasmexport zest_abi_1
func marker() {}

func main() {
    var r request
    line, err := bufio.NewReader(os.Stdin).ReadBytes('\n')
    if err == nil {
        err = json.Unmarshal(line, &r)
    }
    switch {
    case err != nil:
        fmt.Fprintln(os.Stderr, "reading the request:", err)
        os.Exit(1)
    case r.Request == "describe":
        fmt.Println(describe)
    case strings.Contains(r.CommandCheck.Line, "terraform apply"):
        fmt.Println(`{"abi":1,"command_check":{"action":"block","reason":"apply is for a human"}}`)
    default:
        fmt.Println(`{"abi":1,"command_check":{"action":"pass"}}`)
    }
}
```

Build it and add it to Zest:

```sh
go mod init no-apply
GOOS=wasip1 GOARCH=wasm go build -o no-apply.wasm .
zest extension add ./no-apply.wasm --command-check bash
```

It asks for no door, so `add` asks nothing. From the next session on, a `bash` call whose command holds `terraform apply` doesn't run, and the model reads `Not run (denied): the extension no-apply blocked this call, so it never ran. Its reason: apply is for a human`. A command that hides the words, such as a script, gets past it.
