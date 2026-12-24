# MCP servers

Zest can give the model more tools through [Model Context Protocol](https://modelcontextprotocol.io) servers: programs Zest starts on this machine (over stdio) or remote servers it reaches over HTTP. It is built on the official Go SDK, `github.com/modelcontextprotocol/go-sdk`.

## Setting up a server

Servers come only from your [config file](config.md), never from the project: a `.mcp.json`, `.zest/config.toml` or anything else in the project adds no server. `zest --clean` starts no server ([`--clean`](commands.md#zest)). An editor that runs [`zest acp`](acp.md#sessions) can add servers of its own for one session; Zest never saves them.

```toml
[mcp.servers.files]
command = "npx"
args = ["-y", "@modelcontextprotocol/server-filesystem", "/home/me/notes"]

[mcp.servers.tracker]
url = "https://mcp.example.com/mcp"

[mcp.servers.github]
url = "https://api.githubcopilot.com/mcp/"
client_id = "Iv1.0123456789abcdef"
start_timeout_seconds = 60
```

| Key | Default | Meaning |
|---|---|---|
| `mcp.servers.<name>` | none | One server. The name is 1 to 32 letters, digits and `-`; it starts the names of the server's tools, so it can't hold `_`. |
| `command` | none | A program Zest starts and talks to over stdin and stdout: a name looked up on `PATH` or a path, 1 to 4096 bytes with no control characters. Give `command` or `url`, not both. |
| `args` | `[]` | Its arguments, at most 256 strings of at most 4096 bytes each. No shell reads them. |
| `cwd` | unset: your home folder | The folder a program server starts in: an absolute path of at most 4096 bytes. Give it only for a server that should work on one folder, and never point it at a project you don't trust: launchers such as `npx` and `uvx` take their settings and packages from the folder they start in. |
| `url` | none | A remote server's streamable HTTP address, 1 to 2048 printable ASCII characters: `https`, or `http` only on this machine: `localhost` in any letter case or a loopback address, such as `127.0.0.1`, `[::1]` or `[::ffff:127.0.0.1]`, never a name that only resolves there; with no user name, password or fragment. |
| `client_id` | unset: dynamic client registration | For a remote server whose sign-in has no dynamic client registration, such as GitHub's or Slack's: the client ID of the OAuth app you registered with it, 1 to 512 printable ASCII characters. `zest mcp login` then asks for the client secret. |
| `tools` | unset: every tool of the server | The tools the model is offered, by the server's own names (before Zest adds `<server>__`), such as `["search_issues", "get_issue"]`: at most 500 names of 1 to 128 printable ASCII characters, none twice. An empty list is refused: leave the key out to offer every tool. A listed name the server doesn't offer gives a notice when the server starts. Each call of a listed tool still asks, unless autopilot is on. |
| `start_timeout_seconds` | `30` | How long the server may take to start and list its tools, 1 to 600. A server still not ready is off until you start Zest again. |
| `call_timeout_seconds` | `120` | How long one tool call may take, 1 to 86400. |

No shell reads `args`, so `~` and `$HOME` reach the server as written, and `.` means the folder it starts in: write absolute paths (`zest config check` warns). A server inherits your environment without the API key variables, which is how it gets a token of its own; there is no `env` or `headers` key.

A program server starts in your home folder, or the folder its `cwd` names, never in the project: a launcher such as `npx` would otherwise run the version of a package, or the `.npmrc` settings, that a cloned repository ships. `PWD` names that folder, and a relative `command` is found from it. It shares Zest's terminal: it can't read your keys, but it can write to the terminal directly, past Zest's cleaning of what it shows, so set up only servers you trust. It gets the environment a command gets: yours minus the API key variables, `ZEST_*`, `BASH_ENV`, `ENV` and `CDPATH`, plus `AGENT`, `ZEST` and the `GIT_*` variables ([the environment of the commands Zest runs](commands.md#the-environment-of-the-commands-zest-runs)), in a process group of its own, so Ctrl+C in Zest doesn't stop it. Its standard error is kept to explain a failed start and, with [`--trace`](trace.md), written line by line to the trace file, where anything the server logs, such as a token or an address, stays. How Zest stops it is in the next paragraph.

Every server starts, at the same time as the others, when a session opens (in the interactive UI, when the first one opens; the servers then serve every session of that Zest). Each one is bounded by its own `start_timeout_seconds`, the renewal of an expired sign-in included, and Ctrl+C while a session opens, or quitting then, stops waiting for them and stops them all at once, those that had connected included, with SIGTERM and then SIGKILL after 2 seconds; the next session that opens starts them again. When Zest exits, it closes each server's standard input, so the server can save and end on its own; one still running after 5 seconds gets SIGTERM, and after 5 more SIGKILL. As soon as the server has ended, whatever is left in its process group gets SIGTERM and 2 seconds later SIGKILL, so an exit can take up to 13 seconds. After one second Zest says which servers it waits for, on standard error, in the order `zest mcp list` shows them, and one Ctrl+C or signal then kills them all, with what they started; Zest finishes its `--trace` file and its telemetry and exits with code 130. Before that line, a second signal kills them and exits at once. A server that fails to start, exits, takes too long, prints something that isn't MCP on its standard output or needs a sign-in is off until you start Zest again, with a notice saying which and why; the session goes on without it. When a server crashes or ends by itself during a session, Zest stops what is left in its process group the same way at once. A server an [editor](acp.md) starts, or that `zest acp` starts for an editor's session, is off for that session only. `/reload` doesn't restart servers: a changed `mcp.servers` takes effect when Zest starts again. What Zest sends a remote server in secret stays [hidden](#secrets-a-remote-server-repeats) when the server repeats it. A failed token request shows its HTTP status and the error and description the server gave, never the rest of its answer. Zest doesn't follow a redirect to another address: it names that address, and you set `url` to it if you trust it.

Zest reads a server's tools once, when the server starts. A server that changes them later tells Zest, and Zest says so in one line, once per server: `github changed its tools; restart Zest to use them`. `/new` and `/reload` don't bring them in, since the servers serve every session of that Zest. In [an editor](acp.md) each session starts its own servers, so the line says to start a new session. Until then the model keeps the list it has. A server at a `url` may be able to say so only while it answers a call, so the line can come later than the change.

Under `--isolate` (or `shell.runner = "container"`), MCP is off: an MCP server would run outside the container, so Zest starts and connects to none, and says so once when it starts.

## Tools

MCP tools aren't sent to the model one by one: a request with at least one MCP tool carries one more built-in tool, `toolbox`, and none of the MCP tools' schemas, so fifty tools cost about the same few hundred tokens per request as one. A session without MCP tools gets no toolbox. Zest's own tools, such as `bash`, `edit` and `read`, are always sent directly. Through the toolbox the model can:

- `list` the tools, one line each: its name, `<server>__<tool>` such as `github__search_issues`, its server and the first line of its description, 25 a page;
- `search` them by what they do: a tool matches when its name or description holds the words of the query, best matches first, paged like `list`; `server` narrows `list` and `search` to one server;
- `open` one, which gives the server's description (after a line saying which server it comes from and that you set it up) and its input schema;
- `call` one with its arguments.

A call through the toolbox is an MCP call in every way that matters for safety: the approval shows the real server, tool and arguments, *always allow* and its [fingerprint](#fingerprints) work as for any call, the output cap and the strict input checks apply, the session journal records it as an `mcp` action with its server and tool, so recovery treats an interrupted call as possibly carried out, and the trace and the `before_tool` hook name the real tool and its arguments. `list`, `search` and `open` only read the list Zest already has, so they run without asking; the transcript shows them in plain words, such as `searched MCP tools for "issues"` and `opened github.create_issue`. Whether the model finds the right tool this way is a hand check (HC-246).

A tool is left out, with a notice, when:

- its name holds anything but letters, digits, `_` and `-`, or `<server>__<tool>` is longer than 64 characters (the API's limit for a tool name; Zest doesn't shorten or rename it, so a name the model sees always names one tool);
- the server lists two tools of that name;
- its input schema isn't an object schema or is larger than 64 KiB;
- the server lists more than 500 tools, or more than 50 pages of them.

Server names can't hold `_` and are unique, so tools of two servers never share a name, and none can be named `bash`, `edit`, `read` or `skill`. A description over 8 KiB is cut.

A tool the `tools` list leaves out isn't offered at all: the toolbox doesn't hold it, so a call to it is rejected and never reaches the server. A session keeps the tools it started with: a resumed session sends the same tool list, and a call to a tool whose server is now off is rejected as an unknown tool.

## Approval

Every MCP call asks first, outside `--isolate`, unless autopilot is on (below). The prompt shows the server, the tool and the arguments exactly as the model sent them; nothing reaches the server before you answer.

| Answer | Effect |
|---|---|
| `y` | Call it once. |
| `a` | Always allow this tool: Zest saves `<server>__<tool>` with the tool's [fingerprint](#fingerprints) in `permissions.allow_mcp_tools` in your config file and calls it. Later calls of that tool, in this session and later ones, run without asking while the server offers the tool unchanged. Other tools of the server still ask. |
| `n` | Don't call it; the model gets *not run (denied)*. |

Autopilot runs MCP calls without asking, changed tools included. With no terminal and no `--autopilot`, a call that isn't always allowed is denied as `no-approval-channel`. MCP calls are never part of an *allow these N* answer: each asks on its own. The rule lives in Zest's core approval policy, so every front end follows it.

Always-allowed tools are a list in your config file, each a tool name as the model sees it with its fingerprint:

```toml
[permissions]
allow_mcp_tools = [
  { tool = "github__search_issues", fingerprint = "1c05055e9a24d3f43f9e2b01708f4b94bd38af0df82022d68f8c081d42c7662f" },
  { tool = "files__read_file", fingerprint = "88fe8471fc899ebdaceea4cf489fbb7f5814e7a3c4f41a937f3f1c54881aa74e" },
]
```

An item that is a bare name, such as `"github__search_issues"`, is refused when the config loads, as is a tool named twice. Delete an item to make the tool ask again; `/reload` picks up the change. Zest writes items in this inline form; when they are written as `[[permissions.allow_mcp_tools]]` tables instead, `a` can't save and calls the tool once, with a warning.

### Fingerprints

A server can change a tool after you allowed it: a new description tells the model something else, and a new schema takes other arguments. So *always allow* holds only for the tool as it was when you allowed it. Its fingerprint is the SHA-256, in 64 lowercase hex digits, of a canonical JSON encoding ([RFC 8785](https://www.rfc-editor.org/rfc/rfc8785)) of the tool's name on its server, title, description, input schema, output schema and annotations, as the server lists them when it starts. Key order and whitespace in the server's reply don't change it; any change in those six does. The server's name doesn't take part, since the item's `<server>__<tool>` already names it.

For a server that [an editor](acp.md#sessions) names, the fingerprint also covers what the server is: its program with its arguments, or its whole address, what follows the `?` included. The editor chooses the server's name and can give the same name to another program tomorrow, so another server with the same name and an identical tool asks again. The arguments count, since `npx package-a` and `npx package-b` are the same program. Environment variables and header values don't count, since they often hold keys that change; a key in the arguments or the address does, so the tool asks again when that key changes. Your config file gets only the fingerprint, never the program, the arguments or the address. For a server in your config file, only the tool counts, since you chose the server yourself.

When the fingerprint of an always-allowed tool differs from the one saved, the call asks again and says why: `asks: the MCP tool <server>__<tool> changed since you allowed it: the MCP server now gives it a different description, title, annotations or schema, or you allowed it for an editor's server of that name`. For an editor's server it says `asks: the MCP tool <server>__<tool> isn't what Zest saved when you allowed it: the program, arguments or address of the editor's server, or the tool's description, title, annotations or schema, differ`; a tool of an editor's server that you allowed before Zest saved what the server is asks once more in the same words. Zest keeps only the fingerprint, not the old description, schema or server, so the note can't say which of them changed. A server that puts a date or a counter in a description asks again each time it changes, so *Always allow* never lasts for it; `zest mcp list` shows the tool's description now. `a` saves the new fingerprint in place of the old one, `y` calls it once and leaves the old one, and without a terminal the call is denied, with the note in the decision's detail. Under autopilot the call runs, and a line says so, once in a session for each version of the tool: the same note, ending in `; autopilot runs it all the same`; each such call's decision has the note in its detail.

`zest mcp list` shows the fingerprint of each tool of the servers in your config file, so you can write an item by hand.

## Results

The model gets the tool's text, an image or audio as a short placeholder (Zest doesn't send media on), a resource link or an embedded resource as its address and text, and, when there is no other content, the structured content as JSON. A result the server marks as an error reaches the model as an error. A result over `shell.max_output_bytes` keeps its head and tail with `[... N bytes omitted ...]` between, and Zest saves the whole text to a file the result names ([Saved full output](read.md#saved-full-output)). Every result is sanitized like command output. A reply that isn't valid MCP is a failed call. So is an answer of another kind, such as a proxy's web page with `text/html`: the call fails with `it answered with "text/html", not as an MCP server does; check the server's url`, and the server stays on, since it can be reached and only that call got no answer; the server may have carried the call out all the same. When a call times out, or you stop it, the server may still carry it out, so the same call with the same arguments asks when the model sends it again, even under autopilot, and also after the session is resumed: *it repeats an MCP call whose outcome is unknown, so it asks even under autopilot; check its effects first*. Without a terminal it's denied. When the connection breaks during a call, because the server stopped or sent a reply over 16 MiB, the call fails and the model is told the server may have carried it out, so the same call asks again in the same way. A remote server that answers a call with anything but a result, an MCP error or an HTTP refusal (a 4xx status, also from another path of the same server it redirected to) may have carried it out too, such as HTTP 500, 502, 503 or 504, which a proxy also sends when the server behind it was slow, a redirect Zest doesn't follow, or an event stream that ends without the call's result: the model is told so and the same call asks again, but the server stays on. After an HTTP status other than 429, 500, 502, 503 and 504, such as 400, a server that speaks an MCP version before 2026-07-28 loses its connection, though: the next call to it isn't sent, the model is told that it never reached the server, and the server is off. When a program server had ended before the call, the model is told that the call never reached it, and nothing asks because of it. When the connection broke or the program had ended, the server is then off until you start Zest again (`/new` and `/reload` don't start it), and a later call to it is refused without being sent, before any hook or approval. This holds for a program server and a remote one alike; a remote server that can't be reached at all for a call, with nothing listening at its address or a TLS certificate that ran out, is off in the same way, and the model is told the call never reached it. So is a program server that stops reading what Zest sends it: a call too long to hand over ends at its `call_timeout_seconds` or with Ctrl+C, never reached the server, and Zest stops the program. Input from the model over 1 MiB is refused before Zest asks. A call past `call_timeout_seconds` times out and tells the model the server may still carry it out. When the limit passes, or you press Ctrl+C, after the server answered and while Zest still reads a long answer, the call has timed out or is cancelled too, and the model is told that it was carried out.

### Secrets a remote server repeats

A remote server gets two kinds of value from Zest, and may repeat them in what it sends back. Zest puts `…` in place of a value it hides.

- **Credentials** are hidden everywhere, so they reach neither the screen nor the model, the session file, an export, the [telemetry](telemetry.md), an extension or the [trace](trace.md).
- **Every other value** in the `url` or in a header an [editor](acp.md) sends, such as `?env=local`, `?project_ref=…` or `?tools=…`, is hidden only in errors, in results the server marks as errors and in the trace's record of the server's messages. The server's normal results and its tools' names, descriptions and input schemas keep it, since the model may need it, and so does the trace's record of a request to the model that holds such a result.

What makes a value a credential:

| Where it stands | It is a credential when |
|---|---|
| A sign-in | always: the access and refresh tokens, the client secret, the sign-in's code and verifier. The client ID is public. |
| A parameter of the `url`, or a header | the last word of its name is `cookie`, `key`, `apikey`, `token`, `secret`, `password`, `passwd`, `pwd`, `pass`, `passcode`, `passphrase`, `pat`, `auth`, `authorization`, `authentication`, `jwt`, `bearer`, `assertion`, `credential`, `sig` or `signature`, or ends in `token`, `secret`, `password`, `apikey` or `accesskey`; or it is the plural of one of these, except a word that ends in `tokens`, which is nearly always a count; or its whole name is `code`. Words end at any sign that is neither a letter nor a digit and before a capital that follows a small letter, digits and signs at the end of the name don't count, and letter case doesn't matter: `api_key`, `accessToken`, `authtoken`, `X-Auth-Token`, `api_key_2`, `key[]` and `API_KEYS` count, `author`, `monkey`, `max_tokens`, `authType` and `country_code` don't. Nor do `api_key_v2`, `token_v2` and `apiKeyV2`: without the digits, their last word is `v`. |
| A part of such a header | it is a value of a `Cookie`; it follows the scheme of an `Authorization` header, or `Bearer`, `Basic`, `Token`, `ApiKey`, `Api-Key` or `Key` in another one; it is a value in an `Authorization` header's list, such as `Token token=…`, or in another header's list under a name that counts by the row above, so `X-Sentry-Auth: Sentry sentry_key=…, sentry_version=7` hides the key and not the version (such a list is split only at commas: in `X-Auth: key=…; version=7`, everything after `key=` is one value); or it is the password of a `Basic` header, or the user name when the password is empty or ordinary by the next row. |
| Any of these | never when it has 1 to 3 characters, counted without percent escapes, or is `true`, `false`, `none`, `null`, `oauth`, `oauth2`, `bearer` or `basic` in any letter case: such a value is ordinary, so `?auth=oauth` hides no `oauth` in a normal result. |

The name decides, so `sort_key` and `project_key` count as credentials, and a key under a name that doesn't say so, such as `?k=…` or `?secretkey=…`, whose `key` is joined to the word before it, doesn't.

How they are found:

- **Length.** A credential is hidden wherever it stands, also inside a longer word: `?token=dark` hides the start of `darkness`. Any other value is hidden where it stands as a word or number of its own: `?env=local` hides `local` but not `localhost` or `local_time`, and `?v=1` hides `1` but not `1.5`.
- **Spelling.** A value is found as Zest sends it, percent-encoded in capitals or small letters, and with JSON's escapes, such as `\/` and `\u00e9`, and an escape sequence inside it, or one before it that swallows its first letter, doesn't keep it from being found. A server that changes it in another way, such as with HTML's `&amp;`, `\x26`, JSON inside JSON or base64, that puts an invisible character such as a zero-width space inside it, or that splits it over two blocks of a result, gets it past Zest.
- **The address.** Errors show the server's own scheme, host and path in full, and `…` for its query, also when a value of the query is a word of them. A key in the path is shown.
- **Names.** A tool whose name holds a credential is left out, with a notice.

A program server gets no such values from Zest, so its text stays as it is, whatever its `env` holds. Zest's own API keys are hidden in what any server sends ([The key's other protections](keys.md#the-keys-other-protections)).

## Remote servers and sign-in

```text
zest mcp login <server>
```

signs in to a remote server with OAuth: Zest prints the sign-in address and opens it in your browser (the program `$BROWSER` names, split on spaces, with the address added; otherwise `open` on macOS and `xdg-open` elsewhere; it gets the environment a command gets, without the API key variables and `ZEST_*`), waits up to 5 minutes for the browser to come back to a one-time address on `127.0.0.1`, and checks the server works. It uses PKCE and, unless the config gives `client_id`, registers Zest as a client by dynamic client registration. Zest opens only an `https` address, or `http` on this machine. The sign-in names the server by its `url` without the query, so a key in the query doesn't go to the sign-in's own addresses, unless the server's metadata names it with the query. No request Zest makes to a remote server or its sign-in carries a `Referer`, which would hold the address Zest came from, its query included.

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

With `client_id`, `zest mcp login` asks for the client secret on the terminal without echo, or reads it from stdin when stdin isn't a terminal; press Enter for a client without one. The secret goes into the token file, never into the config file.

The tokens, the client ID, the client secret, the token address and the address the sign-in named the server by are kept in `mcp-tokens.json` in Zest's config folder ([Files](files.md)), mode 0600, readable only by you, like the [key file](keys.md); there is no system keychain. Zest refuses the file if it is a link, someone else's, readable or writable by others, larger than 1 MiB, written with a `schema_version` this Zest doesn't read, or damaged; for a damaged one, the message says to delete it and sign in again with `zest mcp login <server>`. An unfinished copy (`.mcp-tokens.json.tmp-*`) that a killed Zest left beside it is removed the next time Zest changes the file. An entry without something a renewal needs, such as one an earlier Zest saved without that address, turns only its own server off, with a notice to sign in again. A saved sign-in is used only for the exact `url` it was made for. When the access token expires, Zest reads the token file again under its lock: it takes a token another Zest has renewed in the meantime, and otherwise renews it with the refresh token, naming the server as the sign-in did, and saves the new one, also when only the refresh token or the expiry is new. The renewal lasts no longer than the start or the call that needs it: a token address that doesn't answer turns the server off once `start_timeout_seconds` pass, or fails a call once `call_timeout_seconds` pass, with the model told that the call never reached the server, and Ctrl+C ends the wait at once; the lock is then free for another Zest. When the wait ends after the server has already replaced the refresh token, the new one is lost, and you sign in again. The renewal follows no redirect, so the refresh token goes only to the token address saved with it; when the renewal fails or the token address answers with a redirect, the call fails with a notice to sign in again; after `zest mcp login <server>`, in another window too, the next call works. `zest mcp logout <server>` forgets the sign-in.

Any program running as you can read the token file, as it can the key file.

## `zest mcp list`

Starts each server, as a session would, prints its list and then stops the servers. The list says whether each connected, its tools under the names the model sees, each with its first description line and its [fingerprint](#fingerprints), the tools it left out and, for a server that is off, why. A process of a server that Zest couldn't stop is named on stderr, also when you stopped the list. It exits 1 when a server is off, 130 when Ctrl+C or a signal stops it, and 0 otherwise; stopped before every server has started or failed, it prints no list; with no server in the config file it says so, naming the file, and exits 0. In the interactive session, the notices at its start say the same for each server.

## The journal and JSON Lines

An MCP call is an action of kind `mcp` with `server`, `name` (the tool's own name) and `arguments` (the exact JSON text the model sent), in the [journal](journal.md) and in [JSON Lines](jsonl.md) output. When Zest stops while a call runs, resume gives it *outcome unknown*, since the server may have carried it out, and the same call later asks even under autopilot. A call that failed but [may have been carried out](#results) has the same status, `outcome_unknown`, in both.
