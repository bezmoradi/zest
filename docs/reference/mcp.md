# MCP servers

Zest can give the model more tools through [Model Context Protocol](https://modelcontextprotocol.io) servers: programs Zest starts on this machine (over stdio) or remote servers it reaches over HTTP. It is built on the official Go SDK, `github.com/modelcontextprotocol/go-sdk`.

## Setting up a server

Servers come only from your [config file](config.md), never from the project: a `.mcp.json`, `.zest/config.toml` or anything else in the project adds no server. `zest --clean` starts no server ([`--clean`](commands.md#zest)). An editor that runs [`zest acp`](acp.md#sessions) can add servers of its own for one session; Zest never saves them.

`zest config add mcp.servers '{name = "files", command = "files-mcp"}'` adds one without opening the file, and `zest config remove mcp.servers files` removes it; `zest mcp off files` [keeps it in the file without starting it](#turning-a-server-off) ([Config](config.md#adding-to-and-removing-from-a-list-with-zest-config-add-and-zest-config-remove)). In the file, each server is a table:

```toml
[mcp.servers.files]
command = "npx"
args = ["-y", "@modelcontextprotocol/server-filesystem", "/home/me/notes"]

[mcp.servers.tracker]
url = "https://mcp.example.com/mcp"

[mcp.servers.github]
url = "https://api.githubcopilot.com/mcp/"
client_id = "Iv1.0123456789abcdef"
issuer = "https://github.com/login/oauth"
start_timeout_seconds = 60

[mcp.servers.metrics]
url = "https://metrics.example.com/mcp"
headers = { Authorization = { env = "METRICS_KEY", scheme = "Bearer" } }
exclude_tools = ["delete_dashboard"]
```

| Key | Default | Meaning |
|---|---|---|
| `mcp.servers.<name>` | none | One server. The name is 1 to 32 letters, digits and `-`; it starts the names of the server's tools, so it can't hold `_`. |
| `command` | none | A program Zest starts and talks to over stdin and stdout: a name looked up on `PATH` or a path, 1 to 4096 bytes with no control characters. Give `command` or `url`, not both. |
| `args` | `[]` | Its arguments, at most 256 strings of at most 4096 bytes each. No shell reads them. |
| `cwd` | unset: your home folder | The folder a program server starts in: an absolute path of at most 4096 bytes. Give it only for a server that should work on one folder, and never point it at a project you don't trust: launchers such as `npx` and `uvx` take their settings and packages from the folder they start in. |
| `url` | none | A remote server's streamable HTTP address, 1 to 2048 printable ASCII characters: `https`, or `http` only on this machine: `localhost` in any letter case or a loopback address, such as `127.0.0.1`, `[::1]` or `[::ffff:127.0.0.1]`, never a name that only resolves there; with no user name, password or fragment. |
| `client_id` | unset: dynamic client registration | For a remote server whose sign-in has no dynamic client registration, such as GitHub's or Slack's: the client ID of the OAuth app you registered with it, 1 to 512 printable ASCII characters. `zest mcp login` then asks for the client secret. |
| `issuer` | none | The sign-in server you registered that app with, as an address with the rules of `url`. `zest mcp login` needs it beside `client_id`, and sends the client secret to no other sign-in server ([Remote servers and sign-in](#remote-servers-and-sign-in)). |
| `headers` | none | For a remote server that wants a fixed key: the headers Zest sends it, each with the environment variable that holds its key, never the key itself ([A key in a header](#a-key-in-a-header)). |
| `tools` | unset: every tool of the server | The tools the model is offered, by the server's own names (before Zest adds `<server>__`), such as `["search_issues", "get_issue"]`: at most 500 names of 1 to 128 printable ASCII characters, none twice. An empty list is refused: leave the key out to offer every tool. A listed name the server doesn't offer gives a notice when the server starts. Each call of a listed tool still asks, unless autopilot is on. |
| `exclude_tools` | unset: none | The tools to leave out, with the rules of `tools`; the model is offered every other one. Give `tools` or `exclude_tools`, not both. |
| `start_timeout_seconds` | `30` | How long the server may take to start and list its tools, 1 to 600. A server still not ready is off until `/reload` or `/new`. |
| `call_timeout_seconds` | `120` | How long one tool call may take, 1 to 86400. |
| `enabled` | `true` | `false` keeps the server in the file without starting it or connecting to it ([Turning a server off](#turning-a-server-off)). |

No shell reads `args`, so `~` and `$HOME` reach the server as written, and `.` means the folder it starts in: write absolute paths (`zest config check` warns). A server inherits your environment without the API key variables, which is how it gets a token of its own; there is no `env` key.

### A key in a header

```toml
headers = { Authorization = { env = "METRICS_KEY", scheme = "Bearer" } }
```

sends `Authorization: Bearer <the value of METRICS_KEY>` with every request to the server. `headers` holds 1 to 16 headers, each with:

- `env`, the name of the environment variable that holds the key: 1 to 64 capital letters, digits and `_`, not starting with a digit. Anything else is refused without showing it, since it may be the key itself. Zest can't tell a key of only capitals, digits and `_` from a name: it takes such a key for a variable that isn't set, and shows it as one in its messages and in `zest config show`.
- `scheme`, if the server wants a word before the key, such as `Bearer`: 1 to 20 letters and `-`. Zest puts a space behind it.

The variable can't be one that holds a secret Zest sends elsewhere: a provider's API key variable, such as `ANTHROPIC_API_KEY` or one that `api_key_env` names, whichever provider is in use, or a telemetry variable, such as `OTEL_EXPORTER_OTLP_HEADERS`. Zest refuses such a config file, and a change that would make one. If the server really needs that key, put it in a variable of its own.

Set the variable in the shell that starts Zest. When it isn't set, is empty, or holds a space or a control character, the server is off, with a message that names the variable, and Zest sends it nothing. Start Zest again after you set it: `/reload` helps only when the config file names another variable. `headers` can't set a header that Zest or HTTP sets itself: `Host`, `Accept`, `Content-Type`, `User-Agent`, `Connection` and the like, and any that starts with `Mcp-` or `Proxy-`.

**Where the key goes.** Only to the scheme, host and port of the server's `url`, whatever the path and the letter case of the host. So a sign-in server elsewhere, or an address the server redirects to, never gets it.

**Where Zest hides it.** Everywhere it hides [its own API keys](keys.md#where-zest-hides-the-key), and, from 4 characters on, in whatever that server repeats, by the rules for [a sign-in's keys](#keys-a-remote-server-repeats). `zest config show` shows only the names of the header and its variable. No command, hook, command tool or MCP server Zest starts gets the variable, also while the server is turned off or Zest runs with `--clean`. After `/reload` with another variable, the old key stays hidden and its variable stays out until you exit Zest.

**With a sign-in.** A server whose `Authorization` header holds a key has no sign-in in the browser: `zest mcp login` refuses it with exit code 2, and Zest doesn't use a sign-in saved before. When the server refuses the key with HTTP 401 or 403, the message names the variable. A key in another header goes along with a sign-in, and with the sign-in's own requests when they go to the same server.

## Turning a server off

```text
zest mcp off files   keep the server in the file, and don't start it
zest mcp on files    start it again
```

`zest mcp off` writes `enabled = false` into the server's table, and `zest mcp on` takes that line out; `zest config set mcp.servers.files.enabled false` does the same, and so does MCP servers in [`/settings`](commands.md#settings). Both keep the server's sign-in and the tools you always allow. In `/settings` or `/mcp-servers` the change [applies by itself](commands.md#when-a-saved-setting-applies); one made with a `zest` command applies when Zest starts, or with `/reload` or `/new` in one that is open. After a run, [a line](commands.md#when-something-new-waits-for-reload) names a server that something else changed meanwhile.

- Zest doesn't start a server that is off or connect to it, and the model doesn't see its tools. No notice says so when a session starts; [`zest mcp list`](#zest-mcp-list) does.
- `zest mcp login` and `logout` still work for it, so you can sign in before you turn it on.
- `zest permissions add mcp` refuses its tools, since it would have to start the server.
- It is off only as an entry of your config file: when an [editor](acp.md#sessions) names a server of its own, that one starts, even under the same name.

## How servers run

A program server starts in your home folder, or the folder its `cwd` names, never in the project: a launcher such as `npx` would otherwise run the version of a package, or the `.npmrc` settings, that a cloned repository ships. `PWD` names that folder, and a relative `command` is found from it.

- **The terminal.** It shares Zest's terminal: it can't read your keys, but it can write to the terminal directly, past Zest's cleaning of what it shows, so set up only servers you trust.
- **The environment.** It gets the environment a command gets: yours minus the API key variables, `ZEST_*`, `BASH_ENV`, `ENV`, `SHELLOPTS`, `BASHOPTS` and `CDPATH`, plus `AGENT`, `ZEST` and the `GIT_*` variables ([the environment of the commands Zest runs](commands.md#the-environment-of-the-commands-zest-runs)).
- **Its standard error** is kept to explain a failed start and, with [`--trace`](trace.md), written line by line to the trace file, where anything the server logs, such as a token or an address, stays.
- **Its process group** is its own, so Ctrl+C in Zest doesn't stop it.

### Starting

Every server starts, at the same time as the others, when a session opens. In the interactive UI that is the first session; the servers then serve every session of that Zest. `/reload` and `/new` bring a changed `mcp.servers`, and start and stop only what the change needs:

- A new server starts, and one that is gone or turned off stops once the change holds.
- A server whose `command`, `args`, `cwd`, `url`, `headers` or sign-in setting changed starts anew beside the old one, which stops once the change holds. When a program server can't start beside the old one, such as one that locks a file, Zest stops the old one and tries once more.
- With only `tools`, `exclude_tools`, `call_timeout_seconds` or `start_timeout_seconds` changed, the server keeps running.
- A server that is off is tried again.

When `/reload` changes nothing or the new session can't open, the servers in use stay as they are, except for one that had to stop first: that one starts again with the next `/reload` or the next session you open, and a line says that it is off. One more thing starts servers again, with the next `/reload`, `/new` or switch in `/sessions`: an `api_key_env` or a server's `headers` that names a variable the running servers still have in their environment, so that no server keeps such a key.

Each one has its own `start_timeout_seconds`, the renewal of an expired sign-in included. Ctrl+C while a session opens, or exiting then, stops waiting for them and stops them all at once, those that had connected included, with SIGTERM and then SIGKILL after 2 seconds; the next session that opens starts them again.

A server that fails to start, exits, takes too long, prints something that isn't MCP on its standard output or needs a sign-in is off until `/reload` or `/new`, with a notice saying which and why; the session goes on without it. One without a usable [key for its header](#a-key-in-a-header) needs a new start of Zest, unless the config file names another variable. With `--print` it is off for that run, and the run's exit code doesn't change. A server an [editor](acp.md) starts, or that `zest acp` starts for an editor's session, is off for that session only.

Zest doesn't follow a redirect to another address: it names that address, and you set `url` to it if you trust it.

### Stopping

When Zest exits, it closes each server's standard input, so the server can save and end on its own. One still running after 5 seconds gets SIGTERM, and after 5 more SIGKILL. As soon as the server has ended, whatever is left in its process group gets SIGTERM and 2 seconds later SIGKILL, and Zest waits up to 2 seconds more for its last output. So an exit can take up to 14 seconds.

After one second Zest says which servers it waits for, on standard error, in the order `zest mcp list` shows them. One Ctrl+C or signal then kills them all, with what they started; Zest finishes its `--trace` file and its telemetry and exits with code 130. Before that line, a second signal kills them and exits at once.

When a server crashes or ends by itself during a session, Zest stops what is left in its process group at once.

### When a server changes its tools

Zest reads a server's tools when the server starts. A server that changes them later tells Zest, and Zest says so in one line, however often the server repeats it: `` github changed its tools; `/reload` uses them ``. `/reload` or `/new` then reads the list again, from the same process, or over a new connection from a server at a `url`. In [an editor](acp.md) each session starts its own servers, so the line says to start a new session. With `--print` it says that the run keeps the list it started with. Until then the model keeps the list it has. From a server at a `url` that announces such reports, Zest keeps one request open to hear them, until the server has reported a change; when it breaks off, or the server answers it with HTTP 408, 429 or a server error, Zest opens it again after 1 second, then after twice as long each time, up to a minute. The same goes for a report of more than 1 MiB, which Zest doesn't read. A server that doesn't take that request, and answers with another status, such as 404, 405 or 501, can say so only while it answers a call, so the line can come later than the change.

### With `--isolate`

Under `--isolate` (or `shell.runner = "container"`), MCP is off: an MCP server would run outside the container, so Zest starts and connects to none, and says so once when it starts.

## Tools

MCP tools aren't sent to the model one by one: a request with at least one MCP tool carries one more built-in tool, `toolbox`, and none of the MCP tools' schemas, so fifty tools cost about the same few hundred tokens per request as one. A session without MCP tools gets no toolbox. Zest's own tools, such as `bash`, `edit` and `read`, are always sent directly. Through the toolbox the model can:

- `list` the tools, one line each: its name, `<server>__<tool>` such as `github__search_issues`, its server and the first line of its description, 25 a page;
- `search` them by what they do: a tool matches when its name or description holds the words of the query, best matches first, paged like `list`; `server` narrows `list` and `search` to one server;
- `open` one, which gives the server's description (after a line saying which server it comes from and that you set it up) and its input schema;
- `call` one with its arguments.

A call through the toolbox is an MCP call in every way that matters for safety: the approval shows the real server, tool and arguments, *always allow* and its [fingerprint](#fingerprints) work as for any call, the output cap and the strict input checks apply, the session journal records it as an `mcp` action with its server and tool, so recovery treats an interrupted call as possibly carried out, and the trace and the `before_tool` hook name the real tool and its arguments. `list`, `search` and `open` only read the list Zest already has, so they run without asking; the transcript shows them in plain words, such as `searched MCP tools for "issues"` and `opened github.create_issue`.

A tool is left out, with a notice, when:

- its name holds anything but letters, digits, `_` and `-`, or `<server>__<tool>` is longer than 64 characters (the API's limit for a tool name; Zest doesn't shorten or rename it, so a name the model sees always names one tool);
- the server lists two tools of that name;
- its input schema isn't an object schema or is larger than 64 KiB;
- the server lists more than 500 tools, or more than 50 pages of them.

Server names can't hold `_` and are unique, so tools of two servers never share a name, and none can be named `bash`, `edit`, `read` or `skill`. A description over 8 KiB is cut.

A tool that `tools` or `exclude_tools` leaves out isn't offered at all: the toolbox doesn't hold it, so a call to it is rejected and never reaches the server. A session you open again has the servers there are now: its next message names the servers that are new, that changed their tools or that are gone, and a call to a tool whose server is now off is rejected as an unknown tool.

## Approval

Every MCP call asks first, outside `--isolate`, unless autopilot is on (below). The prompt shows the server, the tool and the arguments exactly as the model sent them; nothing reaches the server before you answer.

| Answer | Effect |
|---|---|
| `Y` | Call it once. |
| `A` | Always allow this tool: Zest saves `<server>__<tool>` with the tool's [fingerprint](#fingerprints) in `permissions.allow_mcp_tools` in your config file and calls it. Later calls of that tool, in this session and later ones, run without asking while the server offers the tool unchanged. Other tools of the server still ask. |
| `N` | Don't call it; the model gets *not run (denied)*. |

Autopilot runs MCP calls without asking, changed tools included. With no terminal and no `--autopilot`, a call that isn't always allowed is denied as `no-approval-channel`. MCP calls are never part of an *allow these N* answer: each asks on its own. The rule lives in Zest's core approval policy, so every front end follows it.

Always-allowed tools are a list in your config file, each a tool name as the model sees it with its fingerprint:

```toml
[permissions]
allow_mcp_tools = [
  { tool = "github__search_issues", fingerprint = "1c05055e9a24d3f43f9e2b01708f4b94bd38af0df82022d68f8c081d42c7662f" },
  { tool = "files__read_file", fingerprint = "88fe8471fc899ebdaceea4cf489fbb7f5814e7a3c4f41a937f3f1c54881aa74e" },
]
```

An item that is a bare name, such as `"github__search_issues"`, is refused when the config loads, as is a tool named twice. Delete an item to make the tool ask again; `/reload` picks up the change. Zest writes items in this inline form; when they are written as `[[permissions.allow_mcp_tools]]` tables instead, `A` can't save and calls the tool once, with a warning.

### Fingerprints

A server can change a tool after you allowed it: a new description tells the model something else, and a new schema takes other arguments. So *always allow* holds only for the tool as it was when you allowed it. Its fingerprint is the SHA-256, in 64 lowercase hex digits, of a canonical JSON encoding ([RFC 8785](https://www.rfc-editor.org/rfc/rfc8785)) of the tool's name on its server, title, description, input schema, output schema and annotations, as the server lists them when it starts. Key order and whitespace in the server's reply don't change it; any change in those six does. The server's name doesn't take part, since the item's `<server>__<tool>` already names it.

For a server that [an editor](acp.md#sessions) names, the fingerprint also covers what the server is: its program with its arguments, or its whole address, what follows the `?` included. The editor chooses the server's name and can give the same name to another program tomorrow, so another server with the same name and an identical tool asks again. The arguments count, since `npx package-a` and `npx package-b` are the same program. Environment variables and header values don't count, since they often hold keys that change; a key in the arguments or the address does, so the tool asks again when that key changes. Your config file gets only the fingerprint, never the program, the arguments or the address. For a server in your config file, only the tool counts, since you chose the server yourself.

When the fingerprint of an always-allowed tool differs from the one saved, the call asks again and says why: `asks: the MCP tool <server>__<tool> changed since you allowed it: the MCP server now gives it a different description, title, annotations or schema, or you allowed it for an editor's server of that name`. For an editor's server it says `asks: the MCP tool <server>__<tool> isn't what Zest saved when you allowed it: the program, arguments or address of the editor's server, or the tool's description, title, annotations or schema, differ`; a tool of an editor's server that you allowed before Zest saved what the server is asks once more in the same words. Zest keeps only the fingerprint, not the old description, schema or server, so the note can't say which of them changed. A server that puts a date or a counter in a description asks again each time it changes, so *Always allow* never lasts for it; `zest mcp list` shows the tool's description now. `A` saves the new fingerprint in place of the old one, `Y` calls it once and leaves the old one, and without a terminal the call is denied, with the note in the decision's detail. Under autopilot the call runs, and a line says so, once in a session for each version of the tool: the same note, ending in `; autopilot runs it all the same`; each such call's decision has the note in its detail.

`zest mcp list` shows the fingerprint of each tool of the servers in your config file, and `zest permissions add mcp <server>__<tool>` reads it from the server and saves the item, so you don't copy it.

## Results

The model gets:

- the tool's text;
- an image or audio as a short placeholder, since Zest doesn't send media on;
- a resource link or an embedded resource as its address and text;
- the structured content as JSON, when there is no other content.

A result the server marks as an error reaches the model as an error. A result over `shell.max_output_bytes` keeps its head and tail with `[... N bytes omitted ...]` between, and Zest saves the whole text to a file the result names ([Saved full output](read.md#saved-full-output)). Every result is sanitized like command output. Input from the model over 1 MiB is refused before Zest asks.

### When a call fails

A call whose outcome is unknown may have done its work. So when the model sends the same call with the same arguments again, it asks, also after the session is resumed: *it repeats an MCP call whose outcome is unknown, so it asks; check its effects first*. Without a terminal it's denied. Under autopilot that holds while the kind [`repeats`](commands.md#what-autopilot-still-asks-for) is on; until you turn it on, the call runs, and a line says `the last run of this was cut off, so it may happen twice; autopilot runs it all the same`.

| What happened | What the model is told | The same call asks again | The server |
|---|---|---|---|
| The call passed `call_timeout_seconds`, or you stopped it | It timed out or was cancelled; the server may still carry it out | Yes | Stays on |
| The same, but the server had answered and Zest was still reading a long answer | It was carried out | Yes | Stays on |
| The connection broke during the call: the server stopped, or sent a reply over 16 MiB | The server may have carried it out | Yes | Off |
| A remote server answered with HTTP 500, 502, 503 or 504, which a proxy also sends when the server behind it was slow, with a redirect Zest doesn't follow, or with an event stream that ends without the call's result | The server may have carried it out | Yes | Stays on |
| The server answered with neither a result nor an error | `it answered without a result`, and that the server may have carried it out | Yes | Stays on |
| A remote server answered with a page of another kind, such as a proxy's web page | `it answered with "text/html", not as an MCP server does; check the server's url`, and that the server may have carried it out | Yes | Stays on |
| A remote server refused the call with an MCP error or a 4xx status, also from another path of the same server it redirected to | The status or the error's message | No | Stays on (one exception below) |
| A program server had ended before the call, or a remote one can't be reached at all, such as with nothing listening or a TLS certificate that ran out | The call never reached the server | No | Off |
| A program server stopped reading: a call too long to hand over ends at `call_timeout_seconds` or with Ctrl+C | The call never reached the server | No | Zest stops it; off |

A reply that isn't valid MCP is a failed call too.

After an HTTP status other than 429, 500, 502, 503 and 504, such as 400, a server that speaks an MCP version before 2026-07-28 loses its connection: the next call to it isn't sent, the model is told that it never reached the server, and the server is off.

A server that is off stays off until `/reload` or `/new` tries it again; `/sessions` doesn't. A later call to it is refused without being sent, before any hook or approval, and the model is told that it never reached the server.

### Keys a remote server repeats

A remote server may repeat what Zest sends it. Two rules hold for what Zest shows:

- **An address has nothing after its `?`.** Where Zest names an address, such as the server's own in an error or one the server redirects to, `…` stands for the query, which can hold a key.
- **The keys of a sign-in and of `headers` are hidden.** The access and refresh tokens, the client secret, the sign-in's code and verifier, and a key from the server's `headers` show as `…` wherever the server repeats them: in a result, an error, a tool's description or input schema, and in the [trace](trace.md). So they reach neither the screen, the model, the session file, an export, the [telemetry](telemetry.md) nor an extension. A tool whose name holds one is left out, with a notice. The client ID is public, so it stays.

Zest finds such a key as it was sent, percent-encoded, with JSON's escapes, such as `\/`, and with an escape sequence inside it. A server that changes it in another way, such as with base64, that puts an invisible character inside it or that splits it over two blocks of a result gets it past Zest. A key of 1 to 3 characters isn't hidden, since it would match ordinary text.

Zest doesn't look for any other value it sends: when a server repeats a key from its `url`, in the path or after the `?`, or from a header an [editor](acp.md) sends, that key reaches the screen, the model and the saved session like any other text. Where a server offers a sign-in or takes a key [in a header](#a-key-in-a-header), prefer that to a key in the `url`.

Zest's own API keys are hidden in what any server sends, a program server included ([The key's other protections](keys.md#the-keys-other-protections)).

## Remote servers and sign-in

```text
zest mcp login <server>
```

signs in to a remote server with OAuth: Zest prints the sign-in address and opens it in your browser (the program `$BROWSER` names, split on spaces, with the address added; otherwise `open` on macOS and `xdg-open` elsewhere; it gets the environment a command gets, without the API key variables and `ZEST_*`), says so at once when the browser doesn't open, waits up to 5 minutes for the browser to come back to a one-time address on `127.0.0.1`, and checks the server works. Only an answer to this sign-in counts: a page that comes back from another one, or a tab you reload, says so and changes nothing. A refusal that comes back without the `state` of this sign-in could be from any page: Zest says once that one arrived, shows none of its text and still waits, so press Ctrl+C if it was yours. It uses PKCE and, unless the config gives `client_id`, registers Zest as a client by dynamic client registration. Zest opens only an `https` address, or `http` on this machine. The sign-in names the server by its `url` without the query, so a key in the query doesn't go to the sign-in's own addresses, unless the server's metadata names it with the query. No request Zest makes to a remote server or its sign-in carries a `Referer`, which would hold the address Zest came from, its query included.

Zest finds out how to name the server and where to sign in from metadata at the addresses the MCP specification lists, one after the other. What a request for it is answered with decides what happens next, the same for every `url` and each of these addresses:

| Answer | What Zest does |
|---|---|
| No answer (the connection fails), 408, 429, 502, 503 or 504 | Zest starts the sign-in over once. When a request fails so again, the sign-in stops, names the address and the reason, and says to try again: the metadata may be there, and going on could sign in for the wrong server. |
| A redirect Zest doesn't follow, such as one from `https` to `http` | The same, without saying to try again. |
| 500 | Zest asks once more. A second 500 counts as no metadata there, since some servers answer 500 for every path they don't know. |
| Any other error, such as 401, 403 or 404 | No metadata there: Zest goes on to the next address. The specification has clients try the addresses in order, and [RFC 9728](https://www.rfc-editor.org/rfc/rfc9728#section-3.2) gives an error answer no meaning of its own; metadata is there to be read before signing in, and a server that guards every path answers 401 or 403 also where it has none. |
| 200 without usable metadata, such as a web page or metadata that names something else | For the server's own metadata, Zest goes on to the next address. For the sign-in's, the sign-in stops and gives the reason. |

With no metadata at any of them, Zest names the server by its `url` without the query and looks for the sign-in at the server's own root. When the server answers the MCP request itself with 403, and not to ask for more scopes, `zest mcp login` says so and asks for no metadata.

`zest mcp login` checks that it can use the token file before anything else, so a damaged one stops it before the browser opens.

An app you registered by hand belongs to one sign-in server, and a server that names another one could collect its secret. So with `client_id`, Zest compares the sign-in server the MCP server names with `issuer` (a `/` at the end makes no difference) before it opens the browser or sends anything there. When they differ, the sign-in stops with exit code 1 and names both. Without `issuer`, `zest mcp login` asks for no secret, exits 2 and prints the line to add; add it only if that is where you registered the app. The address in that line comes from the server, so when the server answers with an error, such as HTTP 404, instead of asking for a sign-in, it exits 1 with that error and prints no line.

With `client_id` and `issuer`, `zest mcp login` asks for the client secret on the terminal without echo (Ctrl+Z does nothing there, and Ctrl+C saves nothing and exits 130), or reads it from stdin when stdin isn't a terminal; press Enter for a client without one. A secret that [fills the terminal's line](keys.md#how-long-a-key-can-be), 4,095 characters on Linux and 1,023 on macOS, may have lost its end, so Zest refuses it, stores nothing and exits 2; pipe it in instead, up to 4096 bytes. In the terminal's background it exits 2 instead of asking. The secret goes into the token file, never into the config file.

### The token file

`mcp-tokens.json` in Zest's config folder ([Files](files.md)) keeps the tokens, the client ID, the client secret, the token address and the address the sign-in named the server by. It has mode 0600, readable only by you, like the [key file](keys.md); there is no system keychain. Any program running as you can read it, as it can the key file.

A saved sign-in is used only for the exact `url` it was made for. `zest mcp logout <server>` forgets it.

Zest refuses the file if it is a link, someone else's, readable or writable by others, larger than 1 MiB, written with a `schema_version` this Zest doesn't read, or damaged. For a damaged one, the message says to delete it and sign in again with `zest mcp login <server>`. An entry without something a renewal needs turns only its own server off, with a notice to sign in again. An unfinished copy (`.mcp-tokens.json.tmp-*`) that a killed Zest left beside it is removed the next time Zest changes the file.

### Renewing a sign-in

When the access token expires, Zest reads the token file again under its lock. It takes a token another Zest has renewed in the meantime, and otherwise renews it with the refresh token, naming the server as the sign-in did, and saves the new one, also when only the refresh token or the expiry is new.

- **How long it takes.** No longer than the start or the call that needs it. A token address that doesn't answer turns the server off once `start_timeout_seconds` pass, or fails a call once `call_timeout_seconds` pass, with the model told that the call never reached the server. Ctrl+C ends the wait at once; the lock is then free for another Zest. When the wait ends after the server has already replaced the refresh token, the new one is lost, and you sign in again.
- **When it fails.** The renewal follows no redirect, so the refresh token goes only to the token address saved with it. When it fails or the token address answers with a redirect, the call fails with a notice to sign in again; after `zest mcp login <server>`, in another window too, the next call works. A failed token request shows its HTTP status and the error and description the server gave, never the rest of its answer.

## `zest mcp list`

Starts each server that is [turned on](#turning-a-server-off), as a session would, prints its list and then stops the servers. The list says whether each connected, its tools under the names the model sees, each with its first description line, which ends in `…` when text was left out, and its [fingerprint](#fingerprints), the tools it left out and, for a server that failed, why it is off. A server you turned off has one line, ``files: turned off; `zest mcp on files` turns it on``, and doesn't change the exit code. A process of a server that Zest couldn't stop is named on stderr, also when you stopped the list. It exits 1 when a server failed, 130 when Ctrl+C or a signal stops it, and 0 otherwise; stopped before every server has started or failed, it prints no list; with no server in the config file it says so, naming the file, and exits 0. In the interactive session, the notices at its start say the same for each server.

## The journal and JSON Lines

An MCP call is an action of kind `mcp` with `server`, `name` (the tool's own name) and `arguments` (the exact JSON text the model sent), in the [journal](journal.md) and in [JSON Lines](jsonl.md) output. When Zest stops while a call runs, resume gives it *outcome unknown*, since the server may have carried it out, and the same call later asks, under autopilot only while the kind [`repeats`](commands.md#what-autopilot-still-asks-for) is on. A call that failed but [may have been carried out](#results) has the same status, `outcome_unknown`, in both.
