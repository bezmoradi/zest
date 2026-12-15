# The API key

Zest needs an API key for the provider in use: Anthropic's by default, or OpenAI's when `provider.name` is `"openai"` ([OpenAI](openai.md)). Each provider has its own key, and Zest reads it from one of two places:

| Source | Anthropic | OpenAI | Notes |
|---|---|---|---|
| `file` | `api-key` in Zest's config folder | `openai-api-key` in Zest's config folder | Plain text, one line. `zest key set` and the welcome screen write the current provider's file. With `ZEST_HOME` set, the config folder is `$ZEST_HOME`. |
| `env` | The `ANTHROPIC_API_KEY` environment variable | The `OPENAI_API_KEY` environment variable | Zest says once per state folder that it is using the variable. |

A provider reads only its own key file and its own variable, so an Anthropic key is never sent to OpenAI, or the other way round. When no source is configured, Zest uses the provider's key file if it exists, else the variable. A key file that exists but can't be used stops Zest with an error; Zest never falls back to the variable past a key file it refused, so a broken or public key file is always noticed.

When there is no key, `zest --print`, `zest key status` and the other commands that need one stop with `no API key found`, the reason, and how to add one: run plain `zest`, which opens the [welcome screen](commands.md#the-welcome-screen), or `zest key set`, or set the variable. With `key_source = "env"` it names only the variable.

## Choosing the source: `key_source` and `api_key_env`

Two keys in the [config file](config.md)'s table for the provider, `[provider.anthropic]` or `[provider.openai]`, choose where its key comes from:

```toml
[provider.anthropic]
key_source = "file"
api_key_env = "ANTHROPIC_API_KEY"
```

- `key_source` is `"file"` or `"env"`. When it is set, Zest uses only that source: with `"file"` and no key file, Zest stops with exit code 2 even if the variable is set, and with `"env"` it ignores the key file. Unset (the default), Zest uses the key file if it exists, else the variable, as above.
- `api_key_env` names the variable the `env` source reads. Default: `ANTHROPIC_API_KEY`, or `OPENAI_API_KEY` in `[provider.openai]`. It must be a variable name: letters, digits and underscores, not starting with a digit.
- `zest key set`, the welcome screen and `zest key rm` work only on the current provider's key file, so with `key_source = "env"` they say the source can't store a key, and plain `zest` never opens the welcome screen.
- `zest key status` and `zest config show` say which source is in use; neither prints the key.

## The key file is plain text

**Any program running as you can read the key file**: an editor plugin, a script, and every command Zest runs on your machine, whether you approved it, autopilot let it through, or the allowlist did. Zest keeps the key out of the environment of the commands it runs, but it can't hide a file in your own home folder from them. A key in an environment variable is no safer from them: Zest's own process still holds the variable, and a command running as you can read a process's environment, such as through `/proc/<pid>/environ` on Linux. `--isolate` doesn't mount your home folder, and refuses to start in a folder that is or holds your home folder or Zest's config folder, so a command it isolates can't read the file. Storage in the system keychain is planned for a later version.

Zest refuses the key file, with a message naming the problem, when:

- other users can read or change it (any group or other permission bit, such as mode `0644`): run `chmod 600` on it, or `zest key set` to write a new one;
- another user owns it;
- it is a symbolic link, a folder or another kind of non-regular file;
- it is larger than 4096 bytes, or what it holds, trimmed of surrounding spaces and line breaks, is empty or contains spaces or control characters.

## `zest key`

```text
zest key set      read the key from the terminal without echo and store it in the provider's key file
zest key status   say where the key comes from: the provider's key file, or its variable
zest key rm       delete the provider's key file
```

- `zest key set` reads from the controlling terminal (`/dev/tty`), never from an argument or from standard input, so the key stays out of your shell history and the process list. It turns echo off before it shows the prompt and discards anything typed before then. It writes a temporary file with mode `0600` in the config folder, flushes it to disk and renames it over the key file, so a crash leaves either the old file or the new one, and replacing a public key file makes it private. Before it writes, it deletes any `.api-key-*` file (`.openai-api-key-*` for OpenAI) in the config folder: a copy of the key that an interrupted `zest key set` left behind. Ctrl+C stores nothing and exits 130; an empty answer stores nothing and exits 2.
- `zest key status` exits 0 when a usable key exists, and 2 with the same message a run would give when none does or the key file is refused. It never prints the key.
- `zest key rm` exits 0 whether or not there was a file to delete. It also deletes those leftover copies and says how many it removed; if one can't be deleted, it exits 1. Afterwards Zest falls back to the variable, if it is set.

## The key's other protections

- Commands Zest runs never get a provider's key variable in their environment: not `ANTHROPIC_API_KEY` or `OPENAI_API_KEY`, and not a variable `api_key_env` names in any `[provider.*]` table, whichever provider is in use and whichever source the key came from.
- The key never appears in Zest's logs, journals, errors or output.
- When a tool reads a file or runs a command whose output holds a key Zest knows (the key in its key file for either provider, or the value of a key variable `api_key_env` names), Zest replaces each copy with `[Zest's API key, hidden]` before the model, the screen or the session journal gets the result. A key that appears in some other form, such as split across lines or encoded, isn't found.
- Zest sends the key only to the current provider's endpoint: with every model request, with the model-list request `zest config check` makes to check `model.id` (see [config.md](config.md)), and with the model-list request the welcome screen makes to check a key you paste.
