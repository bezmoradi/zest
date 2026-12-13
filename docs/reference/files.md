# Where Zest keeps its files

| What | Linux and WSL | macOS |
|---|---|---|
| Config folder: `config.toml`, the key files `api-key` (Anthropic) and `openai-api-key` (OpenAI), the MCP token file `mcp-tokens.json`, `themes/` | `~/.config/zest`, or `$XDG_CONFIG_HOME/zest` | `~/Library/Application Support/zest`, or `$XDG_CONFIG_HOME/zest` |
| State folder: `sessions/` (each session's journal, and its `<id>.output/` folder of [saved full outputs](read.md#saved-full-output)), `logs/zest.log`, and with [`--trace`](trace.md) `logs/trace-<session-id>.jsonl` | `~/.local/state/zest`, or `$XDG_STATE_HOME/zest` | the same folder as the config, or `$XDG_STATE_HOME/zest` |

Zest also reads your `~/.agents/AGENTS.md` and [skills](skills.md) from `~/.agents/skills/` and the project's `.agents/skills/`, files other agents share. It never writes to them or creates them, and `ZEST_HOME` doesn't move them.

A few small files sit next to those above:

- In the state folder, `first-run-notice-shown`, `env-key-notice-shown` and `allowlist-offer-shown`: empty files that record that a one-time notice was shown. Delete one to see its notice again.
- Lock files, mode 0600: `config.toml.lock` beside the config file and `mcp-tokens.json.lock` beside the token file, which stay in place, and `sessions/<id>.lock` beside each journal, which `zest sessions rm` deletes with the session.
- Temporary files that start with a dot, such as `.config.toml.tmp-*`, which exist only while Zest replaces a file. A copy of the key that an interrupted `zest key set` leaves behind is deleted by the next `zest key set` or `zest key rm` ([The API key](keys.md)).

`ZEST_HOME`, when set to an absolute path, puts everything in that one folder. `zest config path` prints the exact paths on your machine.

Zest creates these folders with mode 0700, and the key file, the MCP token file, session files, saved outputs and the log file with mode 0600; it refuses a key file or token file that other users can read. If it can't set the log file to 0600, it says so on stderr and runs with logging off. The token file holds the sign-ins of remote [MCP servers](mcp.md). A session holds your prompts, the model's replies and thinking, every command and MCP tool call with its output (capped at 64 KiB by default, with the whole output of a cut result, up to 32 MiB, in the session's `<id>.output/` folder), the text of every edit and every image attached to a prompt, so it can hold file contents and any secret that appeared in output. Sessions, their saved outputs included, are kept until you delete them with `zest sessions rm <id>`, or until `sessions.retention_days` in the config file expires them. Deleting a session doesn't reach backups or synced copies of the folder. See [The API key](keys.md) and [the session journal](journal.md).
