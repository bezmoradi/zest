# Extensions

An extension is a WebAssembly module you install to shape what Zest does: filter what the model reads from a tool (`output_filter`), check a command or an edit before it runs (`command_check`, `edit_check`), or add tools the model can call (`tool`). Zest runs it inside its own process with the [wazero](https://wazero.io) interpreter, in a sandbox whose memory and time are capped, and it reaches files, the network or commands only through the doors you allowed when you installed it.

This release installs, checks, lists and loads extensions: `zest extension` manages them, and every session loads each one that is on, refusing a wrong one before anything is sent. Running their filters, checks and tools during a session comes in a later release.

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

`y` appends an `[[extensions]]` entry whose `grants` are exactly those doors; anything else writes nothing and exits 2 with `doors not confirmed`. There is no partial grant: an extension gets every door it asks for or isn't installed. Without a terminal, such as in a script, give each door with `--grant <door>`; the flags must name exactly the doors the module asks for, or nothing is written and Zest names the missing or extra door. A module that asks for no door is added without a question.

`--name <name>` sets the entry's name (default: the file's name without `.wasm`): 1 to 32 lowercase letters, digits and hyphens, starting with a letter.

Without `--copy`, the entry points at your file by its absolute path, and Zest notes when that file is in the session's folder or a git work tree, where a build or the model's commands can replace it. A replaced file is refused at the next load by its pin, but `--copy` avoids that: Zest writes the exact bytes it checked and hashed to `<config folder>/extensions/<name>.wasm` (folder 0700, file 0600), the entry points there, and Zest never touches your file again. `--copy` refuses when that path already exists. The copy is written under the config file's lock before the entry, and removed again if the config file can't be written.

Every change applies from the next session.

## Managing extensions

| Command | What it does |
|---|---|
| `zest extension add <path> <kinds> [--name <name>] [--copy] [--grant <door>]...` | Check, confirm and add a module, as above |
| `zest extension pin <name> [--copy <path>] [--grant <door>]...` | Trust a new build: load the entry's module as it is now, or with `--copy <path>` the file at that path, show the pinned and new hash, the module's path and modification time and every door it asks for, new ones marked `(new)`, and ask, even when no door is new, since a new build is new code. `y` writes the new `sha256` and `grants`; with `--copy` the new bytes replace Zest's copy, and are put back if the config file can't be written. The same hash says `already pinned` and asks nothing. `--copy` on an entry that points at your own file is refused |
| `zest extension off <name>` | Set `enabled = false`: the extension acts as if it weren't installed, and its module isn't read |
| `zest extension on <name>` | Load and check the module against its pin and grants, then turn it on; a changed file or a door not granted is refused, pointing at `pin` |
| `zest extension remove <name>` | Delete the entry, and Zest's copy of the module when the entry uses one; never your own file |
| `zest extension list` | Each entry's name, on or off, kinds and tools, doors, module path (marked when it is Zest's copy), short hash, and `file changed since pinned` or `file missing` |

Exit codes: 0 done, 2 refused or not confirmed with nothing written, 1 when the config file couldn't be written. `zest config set`, `add` and `remove` refuse the `extensions` key and point here.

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
| `module` | Required. The absolute path of the module: a regular file you (or root) own, that other users can't write, in a folder other users can't write |
| `sha256` | Required. The module's SHA-256, 64 lowercase hex digits: the pin |
| `grants` | The doors you allowed (below); default `[]`. Must cover every door the module declares |
| `enabled` | `false` turns the extension off; default `true` |
| `output_filter` | `{ tools = [...] }`: the tools whose results it filters. Each tool must belong to a source the module declares: `bash` and command tools are `command`, `shell_output` and `shell_stop` are `background`, `read`, `search`, `skill` and `explore` are their own, and `toolbox` is `mcp` |
| `command_check` | `{ tools = [...] }`: `bash` or command tools whose commands it checks |
| `edit_check` | `{}` |
| `tool` | `{}`: offer the module's tools |

At least one of the last four is required, and each must be a kind the module declares.

## Doors

A door string names what the extension may reach. `<folder>` is `{project}` (the session's folder), `~` or `~/<path>`, or an absolute path, with no `..` and no glob. `<host>` is a lowercase name (`api.github.com`), `*.example.com` for its subdomains, or a literal IP address (`192.0.2.7`, `[2001:db8::7]`), never a port, a path or a scheme.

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

Refused at every load even when granted: a `files` folder that is or lies inside Zest's config or state folder, the key file's folder, the `--config` file's folder, `/proc`, `/sys` or `/dev`; for an extension with `state`, a `files` folder that is `/state`, inside it, or `/`; two `files` grants on one folder or one inside the other, such as `files.read:{project}` with `files.write:{project}` (`files.write` reads too, so declare one); and `env:` of a variable Zest keeps from the programs it starts. When the refusal depends on where the session runs, such as `files.write:~` with `files.read:{project}` in a project under your home folder, the extension is unavailable for that session with a warning naming the grants and the folder, and Zest starts; the same entry works in a session started elsewhere.

## When a session starts

Zest loads every extension that is on, in this order, each step only after the one before passed:

1. The entry's keys; the module file, opened without following a final link and without blocking, so a FIFO path can't hang the start; its SHA-256 against the pin.
2. Zest's own reading of the module's bytes against the shape rules and limits below.
3. Compiling, at most 10 seconds, one module at a time.
4. `describe`, in the closed environment, with 512 MiB of memory, 10 seconds and an answer of at most 4 MiB.
5. The answer's checks: revisions, resources, kinds, tools and doors; every `zest` import belongs to a declared door; every declared door is granted; the module's starting memory fits its `memory_mib`; the grants' folders and variables.

A wrong entry or module refuses the start with exit code 2, naming the extension and the problem, before anything is sent. A module whose bytes changed says so with both hashes and its modification time:

```text
zest: extension go-tools: /home/me/src/go-tools/go-tools.wasm changed since it was pinned (pinned 9f2c…, now 41ab…, modified 2026-12-19 10:14). If you rebuilt it, run zest extension pin go-tools; if you didn't, something else changed it
```

A module that takes longer than 10 seconds to compile, or whose `describe` traps, runs out of memory, exits with another code than 0 or doesn't finish in time, doesn't stop Zest: the session starts with a warning that the extension is unavailable and why.

[`zest config check`](config.md#zest-config) loads the extensions the same way, except for the checks that depend on the session's folder, and exits 2 for both kinds of problem, naming the extension.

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

### Toolchains

- **Go** (1.24 or later): `GOOS=wasip1 GOARCH=wasm go build`, with `//go:wasmexport zest_abi_1` on an empty function and `//go:wasmimport zest <name>` on the host functions you use. Not `-buildmode=c-shared`.
- **Rust**: target `wasm32-wasip1`, a `#[no_mangle] pub extern "C" fn zest_abi_1() {}`, and `-C link-arg=--export=zest_abi_1` in `RUSTFLAGS`, since a binary crate doesn't export it otherwise; imports with `#[link(wasm_import_module = "zest")]`.
- **TinyGo**: `-target=wasip1` with the same directives as Go; call each `//go:wasmimport` function directly, since TinyGo can't use one as a value. TinyGo puts about 670 locals in one runtime function, inside the 2,000 limit.
- **C**: wasi-sdk with `--target=wasm32-wasip1`, `__attribute__((export_name("zest_abi_1")))` and `__attribute__((import_module("zest")))`.

A guest that does TLS itself needs the `clock` door for certificate times, and should hold `random`.
