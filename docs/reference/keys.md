# The API key

Zest needs an API key for the provider in use: Anthropic's by default, or that of the provider `provider.name` names. Each provider has its own key, except [a server you added](other-servers.md) that needs none. With OpenAI, Zest can use [your ChatGPT plan](openai.md#your-chatgpt-plan) instead of a key. Zest reads the key from one of three places:

| Source | Anthropic | OpenAI | Google Gemini | Notes |
|---|---|---|---|---|
| `file` | `api-key` in Zest's config folder | `openai-api-key` in Zest's config folder | `gemini-api-key` in Zest's config folder | Plain text, one line. `zest key set` and the welcome screen write the current provider's file, and the Provider list of `/settings` that of any provider ([Commands](commands.md#changing-an-api-key)). With `ZEST_HOME` set, the config folder is `$ZEST_HOME`. |
| `env` | The `ANTHROPIC_API_KEY` environment variable | The `OPENAI_API_KEY` environment variable | The `GEMINI_API_KEY` environment variable | Zest says once per state folder that it is using the variable. |
| `keychain` | The system keychain entry with service `zest` and account `anthropic` | The entry with service `zest` and account `openai` | The entry with service `zest` and account `gemini` | The macOS Keychain, or on Linux a Secret Service such as GNOME Keyring or KWallet. Used only when `key_source = "keychain"`. |

The other providers' key files, variables and keychain accounts:

| Provider | Key file | Variable | Keychain account |
|---|---|---|---|
| [Grok (xAI)](grok.md) | `grok-api-key` | `XAI_API_KEY` | `grok` |

A provider reads only its own key file and its own variable, so no provider ever gets another one's key. When no source is configured, Zest never looks in the keychain: it uses the provider's key file if it exists, else the variable. A key file that exists but can't be used stops Zest with an error; Zest never falls back to the variable past a key file it refused, so a broken or public key file is always noticed.

When there is no key, `zest --print`, `zest key status` and the other commands that need one stop with `no API key found`, the reason, and how to add one: run plain `zest`, which opens the [welcome screen](commands.md#the-welcome-screen), or `zest key set`, or set the variable. Without a terminal, as in a pipeline, it names the variable first, then `zest key set` in a terminal, and leaves the welcome screen out. With `key_source = "env"` it names only the variable.

## A server of your own

A server you added under a name of your own, as a [`[provider.<name>]` table](config.md#every-key), has a key file or a keychain entry for that name **and** its address: `server-<name>-<12 characters>`, with `-api-key` at the end for the file. The characters come from the address's scheme, host and port. So a key never follows a name to another address: change `base_url` to another host or port, or remove the table and add the same name again with another address, and Zest finds no key there until you enter one.

- `K` in the list of `/provider` changes the key, and `X` removes the server with its key files ([Other servers](other-servers.md#change-or-remove-it)).
- A server without a stored key gets requests without one, since many need none.
- A key that is there but can't be read, such as in a locked keychain, is an error. Zest never sends the request without it.
- No variable is read until `api_key_env` names one. A variable you named that is empty or missing is an error.

## Choosing the source: `key_source` and `api_key_env`

Two keys in the [config file](config.md)'s table for the provider, such as `[provider.anthropic]` or `[provider.openai]`, choose where its key comes from:

```toml
[provider.anthropic]
key_source = "file"
api_key_env = "ANTHROPIC_API_KEY"
```

- `key_source` is `"file"`, `"env"` or `"keychain"`. When it is set, Zest uses only that source: with `"file"` and no key file, Zest stops with exit code 2 even if the variable is set, with `"env"` it ignores the key file, and with `"keychain"` it reads only the keychain entry (see [The system keychain](#the-system-keychain)). Unset (the default), Zest uses the key file if it exists, else the variable, as above.
- With OpenAI, `key_source` can also be `"chatgpt"`: Zest then uses the saved [ChatGPT sign-in](openai.md#your-chatgpt-plan) and neither the key file nor the variable. `zest key set` and `zest key rm` still work on the key file, and say that Zest uses the plan.
- `api_key_env` names the variable the `env` source reads. Default: the provider's variable above. It must be a variable name: letters, digits and underscores, not starting with a digit.
- `zest key set`, the welcome screen and `zest key rm` work on the current provider's key file, or on its keychain entry with `key_source = "keychain"`, so with `key_source = "env"` they say the source can't store a key, and plain `zest` never opens the welcome screen.
- `zest key status` and `zest config show` say which source is in use; neither prints the key.

## The key file is plain text

**Any program running as you can read the key file**: an editor plugin, a script, and every command Zest runs on your machine, whether you approved it, autopilot let it through, or the allowlist did. Zest keeps the key out of the environment of the commands it runs, but it can't hide a file in your own home folder from them. A key in an environment variable is no safer from them: Zest's own process still holds the variable, and a command running as you can read a process's environment, such as through `/proc/<pid>/environ` on Linux. `--isolate` doesn't mount your home folder, and refuses to start in a folder that is or holds your home folder or Zest's config folder, so a command it isolates can't read the file.

Zest refuses the key file, with a message naming the problem, when:

- other users can read or change it (any group or other permission bit, such as mode `0644`): run `chmod 600` on it, or `zest key set` to write a new one;
- another user owns it;
- it is a symbolic link, a folder or another kind of non-regular file;
- it is larger than 4096 bytes, or what it holds, trimmed of surrounding spaces and line breaks, is empty or contains spaces or control characters.

## The system keychain

With `key_source = "keychain"`, the key lives in the system keychain instead of a file: on macOS the login keychain, on Linux the Secret Service on the D-Bus session bus (GNOME Keyring, KWallet or another). `zest key set` and the welcome screen store it there (`Stored the API key in the system keychain (service "zest", account "anthropic").`), `zest key rm` deletes the entry, and `zest key status` and `zest config show` name the entry, never the key. On macOS Zest hands the key to `/usr/bin/security` on its standard input, never as an argument, so it stays out of the process list.

When there is no entry, Zest stops with `no API key found: there is no key in the system keychain (…)` and how to add one. When the keychain can't be used, such as with no D-Bus session bus (a headless machine, a container, WSL without a keyring), no Secret Service on it, or a locked keychain whose unlock prompt was dismissed or can't be shown, as over SSH, Zest stops with `can't use the system keychain:`, the cause, and the two other sources; a run and `zest key status` exit 2, `zest key set` and `zest key rm` exit 1. Zest never falls back to the key file or the variable past a keychain it can't use, and `zest key set` never writes the key file instead. Ctrl+C while the keychain is still answering, such as while its unlock prompt is open, stops Zest at once, but the keychain may still finish the write: `zest key set` and `zest key rm` then say ``stopped waiting for the system keychain (…) to store the key, which it may still do; `zest key status` shows whether it did`` (`to remove the key` for `rm`) and exit 1.

What the keychain does and doesn't protect:

- The key isn't in a file another program can copy from your home folder or a backup, and a locked keychain keeps it from anyone without your login password.
- It doesn't hide the key from programs running as you while the keychain is unlocked. On macOS the entry is made by `security`, so any program running as you can read it with `security find-generic-password -s zest -a anthropic -w`, without a prompt, including a command Zest runs. On Linux any program in your session can ask the Secret Service for it, and the key crosses D-Bus unencrypted inside your session.
- Zest reads the entry again for each request, as it does the key file, so a key changed with `zest key set` or in `/provider` reaches a running session at its next request. A variable is read when Zest starts.

## `zest key`

```text
zest key set      read the key from the terminal without echo and store it in the provider's key file or keychain entry
zest key login    sign in with your browser: to ChatGPT, with OpenAI
zest key logout   sign out of ChatGPT
zest key status   say where the key comes from: the key file, the keychain entry or the variable
zest key rm       delete the provider's key file or keychain entry
```

- `zest key set` reads from the controlling terminal (`/dev/tty`), never from an argument or from standard input, so the key stays out of your shell history and the process list. It turns echo off before it shows the prompt and discards anything typed before then. Ctrl+Z does nothing at the prompt, since suspending Zest there would let the shell turn the echo back on and show the rest of the key. It writes a temporary file with mode `0600` in the config folder, flushes it to disk and renames it over the key file, so a crash leaves either the old file or the new one, and replacing a public key file makes it private. When the key is shorter than 16 characters, it stores it and says how short it is, since a key that short is most likely a paste that went wrong; a placeholder for a local gateway can be that short. Before it writes, it deletes any file in the config folder named like the provider's key file with a dot before and `.tmp-` and more after, such as `.api-key.tmp-*` for Anthropic or `.openai-api-key.tmp-*` for OpenAI: a copy of the key that an interrupted `zest key set` left behind. Ctrl+C stores nothing and exits 130; an empty answer or a key that is [too long](#how-long-a-key-can-be) stores nothing and exits 2, and so does `zest key set` without a terminal or in the terminal's background.
- `zest key login` works for the current provider when it is OpenAI, and exits 2 with another one. It prints the address, opens your browser and waits up to 5 minutes; over SSH it can't sign in. It exits 1 when the sign-in fails and 130 when you stop it with Ctrl+C, and then changes nothing about how Zest connects. `--another-account` signs in with another ChatGPT account.
- `zest key logout` asks OpenAI to end the ChatGPT sign-in and deletes the tokens here. It doesn't change `key_source`, so Zest asks for a new sign-in until you choose an API key. With another provider it exits 2 and names `zest key rm`, which deletes the key.
- In a session, `K` in the list of `/provider` changes the key of any provider, and checks the new key before it replaces the old one ([Commands](commands.md#changing-an-api-key)).
- `zest key status` exits 0 when a usable key exists, and 2 with the same message a run would give when none does or the key file is refused. It never prints the key.
- `zest key rm` exits 0 whether or not there was a key to delete. It also deletes those leftover copies and says how many it removed; if one can't be deleted, it exits 1. Afterwards Zest falls back to the variable, if it is set.

### How long a key can be

Zest stores a key of at most 2900 bytes, in the key file and in the keychain. It refuses a longer one before it writes anything, so the old key stays, and never cuts a key to fit. The field in `/provider`, `/settings` and on the welcome screen says so as soon as you paste it.

A terminal passes on only so much of one line: 4,095 characters on Linux, which drops the rest without a word, and 1,023 on macOS, which beeps and drops the rest and Enter with it. So Zest refuses a line that long at each question it asks without echo, `zest key set`, the client secret of [`zest mcp login`](mcp.md#remote-servers-and-sign-in) and the code of `zest key login`, since its end may be missing, and stores nothing. After the beep on a Mac, press Ctrl+C: deleting characters until Enter works again leaves a value without its end, which Zest can't tell from a whole one once two are gone. For a key of 1,023 characters or more there, use `K` in the list of `/provider` instead. The field for a sign-in code there takes no text longer than 4,096 characters and says so.

## The key's other protections

- Commands Zest runs never get a provider's key variable in their environment: not the [variables above](#the-api-key), such as `ANTHROPIC_API_KEY`, and not a variable `api_key_env` names in any `[provider.*]` table, whichever provider is in use and whichever source the key came from. A variable that `api_key_env` names while Zest runs is taken out with `/reload`, `/new` or a change of provider, for the commands, for the `git` Zest runs itself and for the [MCP servers](mcp.md#how-servers-run), which then start again; it stays out until you exit Zest.
- Zest never writes the key to its logs, journals, errors or output itself.

### Where Zest hides the key

In what follows Zest hides only a value of 16 characters or more, so a placeholder such as `none`, set for a local server, never rewrites that word in your prompt. A tool's result is the exception: there it hides a value of any length, except in Zest's own words about a call it refused or didn't run.

The keys it looks for are the key in the key file of each provider, the two tokens of the ChatGPT sign-in, the key in the system keychain for each provider whose `key_source` is `"keychain"`, and the value of a key variable: each provider's own, such as `ANTHROPIC_API_KEY`, and one `api_key_env` names in any `[provider.*]` table, whichever provider is in use. The variables that the [`headers` of an MCP server](mcp.md#a-key-in-a-header) name count too. A key you type later, such as in `/settings`, counts from then on.

- **A tool's result.** Zest replaces each copy with `[Zest's API key, hidden]` before the model, the screen or the session journal gets the result. It looks before it cuts, so a key that would straddle the cut is hidden whole and a saved full copy holds the placeholder too:
  - a command's output, a background command's and a hook's included, as it arrives;
  - a file the read tool reads, before a long line is cut;
  - a file the search tool searches, before it matches the pattern and cuts a long line, so a search for the key finds nothing;
  - an MCP tool's reply, before a long reply is cut or saved in full.
- **What you send:** a message, also one for the current task or a queued one, a prompt given to `zest` or `--print`, the focus of `/review` or `/compact`, an agent's file and its task, an instruction file, a skill's text, the change `/review` reads and an attached image's file name. Zest says whether it hid a key in your message or in the skill's text.
- **A prompt an earlier session saved** before Zest knew the key: in `zest sessions list`, in the lists of `/sessions` and `/fork`, when Up brings it back, when the session is resumed, in an export, and in the title and the replay an editor gets. The session file itself stays as it is.
- **What the model writes,** such as a command, an edit, an MCP tool's arguments or its answer. The key is hidden wherever Zest shows it: on the screen, in the question before a call, on `--print`'s stderr and stdout, in JSON Lines, in an editor, in an [export](commands.md#in-the-session) and in a [`--trace`](trace.md) file or telemetry. The call itself runs as the model wrote it, and your [hooks](hooks.md) get it that way. While an answer streams, Zest holds back a piece that could be the start of a key until the next piece shows whether it is.
- **A command an [extension](extensions.md#exec) runs,** its arguments and what it gets as input: in the question before it, on the screen, in JSON Lines and in the session journal. Your hooks get the input with the key hidden and the command as it will run.
- **The query or URL of a web search or page read,** wherever Zest shows that line: on the screen, on stderr, in JSON Lines and in an editor, also when the session is opened again.
- **What Zest discards or reports:** a model's reply it doesn't keep, such as a refusal or a `/compact` that came back without a summary, also with a key written with JSON escapes or split over two pieces of text; the reason of a refusal; and the text of an API error, on the screen and in the logs too. An answer that isn't in the API's format, a `build_diff`, an extension's error and a skill's file are checked before they are cut, so no part of a key is left where the cut falls.
- **What else an MCP server sends:** its tools' names, descriptions and input schemas, its errors, the last line of its error output in a notice or in `zest mcp list`, and its messages and error output in a [`--trace`](trace.md) file. A tool whose name holds a key is left out, with a notice.

When Zest can't read one of the places it stores keys in, it says so at the start, since it can't hide a key it can't read.

What Zest doesn't hide:

- **The session file of a reply Zest keeps.** Such a reply is saved and sent back as it came, since the provider can refuse a conversation whose earlier replies changed. So a key in it, or in the query of one of its web searches, stays there.
- **A key in some other form,** such as split across lines, encoded, or with another control character or an invisible one between its letters. That character stays visible or in place there, so the key is never joined again.

A key that terminal escapes, sequences that begin with the ESC character, split is found, also where a long text is cut and in the saved full copy, while the key and its escapes together take at most 16 KiB. Zest then also hides a key inside which it would show an escape it can't finish as a visible `\u001b`.

### Where Zest sends the key

Only to the endpoint of the provider it belongs to, never to an MCP server: Zest refuses `headers` that [name its variable](mcp.md#a-key-in-a-header):

- with every model request;
- with the requests for the provider's model list: those `zest config check`, `/model` and the welcome screen make ([config.md](config.md#what-zest-config-check-checks)), and with Grok, [a server you added](other-servers.md) and [your ChatGPT plan](openai.md#your-chatgpt-plan) also the one Zest makes to learn what a model can do;
- with the request that checks a key you type on the [welcome screen](commands.md#the-welcome-screen) or in `/settings`.

**An open session sends the key to the address it started with.** It reads the key file or the keychain entry again for each request, but uses a new `base_url` only from the next `/new`. A key you change after the address never reaches the old one: before Zest sends a key the session hasn't used yet, it reads the address in the config file again. When that is another address than the session's, the request fails with `this session still uses Anthropic's old API address, so it takes no new key`, and Zest says what to do: start a new session with `/new`, run Zest again with `--print`, or start `zest acp` again in the editor. The key the session has used goes on working.

- It holds wherever the key was changed, also in another window or with `zest key set`, and for a session that `/new` opened on the old address because the config file has a fault.
- When the config file can't be read at that moment, Zest doesn't send the new key either, and says why.
- In a session whose address has changed, `/provider` takes no new key.
- Zest can't know that an address is about to change. Change the address first, then the key.

The tokens of the ChatGPT sign-in also go to OpenAI's sign-in server, which renews and ends them ([Your ChatGPT plan](openai.md#your-chatgpt-plan)).
