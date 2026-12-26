# Where Zest keeps its files

| Folder | Linux and WSL | macOS |
|---|---|---|
| [Config folder](#the-config-folder) | `~/.config/zest`, or `$XDG_CONFIG_HOME/zest` | `~/.zest`, or `$XDG_CONFIG_HOME/zest` |
| [State folder](#the-state-folder) | `~/.local/state/zest`, or `$XDG_STATE_HOME/zest` | the same folder as the config, or `$XDG_STATE_HOME/zest` |

`ZEST_HOME`, when set to an absolute path, puts everything in that one folder. `zest config path` prints the exact paths on your machine.

Zest also reads your `~/.agents/AGENTS.md` and `~/.agents/AGENTS.local.md`, and [skills](skills.md) from `~/.agents/skills/` and the project's `.agents/skills/`, files other agents share. It never writes to them or creates them, and `ZEST_HOME` doesn't move them. An edit the model asks for in your own `~/.agents` is a [protected path](config.md#the-allowlist-is-a-convenience-not-a-security-boundary), and under autopilot it asks, like any write to a dot folder in your home folder. One that reaches those files through a folder `~/.agents` links to, from inside the project, runs.

## Instruction files

When a session starts, and again after each compaction, Zest gives the model these files, in this order:

1. your own `~/.agents/AGENTS.md` and `~/.agents/AGENTS.local.md`, for instructions you want in every project;
2. the project's, from the repository's top folder down to the session root. Each folder gives its `AGENTS.md`, or its `CLAUDE.md` when it has no `AGENTS.md`, never both. Then comes its local file: `AGENTS.local.md`, or `CLAUDE.local.md` when it has none.

- **All of them go to the model provider in full, as written,** local files included, which are personal notes and usually git-ignored. Like every file, they are untrusted: they can't change what Zest asks you.
- **They share a cap of 32 KiB,** yours counted first. A file that would go past it is skipped with a notice naming it.
- **An `@path` in a file stays as written.** Zest doesn't put in the file it names, as some other agents do; the model can read that file itself when it needs it.
- Names are matched exactly, so `agents.md` isn't read, on macOS either. Other agents' files, such as `GEMINI.md`, aren't read, and nor is `~/.claude`.
- Your files may be links to files elsewhere in your home folder. A project's may be a relative link to a file in the session's folder; a link with an absolute target is skipped with a notice.
- A file that has a secret-looking name, such as `.env`, or is in Zest's own folders, by its path or where its link leads, is skipped with a notice.

**Folders below the session root** can have such files too, such as `api/AGENTS.md`. Zest sends them once, with the result of the first `read`, `search` or `edit` in that folder, together with those of the folders between it and the session root. A command doesn't enter a folder, since every command starts in the session root, and a search enters only the folder it was given. These files count toward the same cap. After a compaction they are sent again, and a resumed session remembers which folders it entered.

An [explore helper](explore.md) gets the files of the folders it works in, under a cap of its own. A [`/review`](review.md) reviewer or adjudicator gets the top-level files and those of the folders it works in, under a cap of its own, but never a local file. An [agent](agent.md) starts with the session's own instruction files. `/context` lists every file sent.

## The config folder

| File or folder | What it holds |
|---|---|
| `config.toml` | [Your settings](config.md). It can be a symbolic link, such as one into a folder of dotfiles. |
| `api-key`, `gemini-api-key`, `grok-api-key`, `openai-api-key`, `openrouter-api-key`, `vercel-api-key` | [The API keys](keys.md) for Anthropic, Google Gemini, Grok, OpenAI, OpenRouter and Vercel AI Gateway |
| `chatgpt-login.json` | Your [ChatGPT sign-in](openai.md#your-chatgpt-plan) |
| `mcp-tokens.json` | The sign-ins of remote [MCP servers](mcp.md) |
| `themes/` | Your [themes](themes.md) |
| `prompts/` | [The prompts you saved](commands.md#your-saved-prompts) with `/prompts`, one Markdown file each |
| `extensions/` | Zest's copies of [extension](extensions.md) modules added with `--copy` |

With no `config.toml` at all, the defaults apply. When it is a link, or in a folder that is one, that leads to something that doesn't exist, every command that reads the config stops with exit 2 and names what is missing, so your deny list is never dropped without a word.

Your [skills](skills.md) and [agents](agent.md) aren't here but in `~/.agents/skills/` and `~/.agents/agents/`, which Zest only reads.

## The state folder

| File or folder | What it holds | Deleted |
|---|---|---|
| `sessions/<id>.jsonl` | [The session's journal](journal.md) | with its session |
| `sessions/<id>.output/` | [Saved full outputs](read.md#saved-full-output). One is never overwritten: when a reply reuses a call ID that has one, the new output isn't saved and a warning says so | with its session |
| `sessions/<id>.notes.md`, `<id>.builder-notes.md` | The [notes](config.md#session-notes) the model keeps, and the [builder](builder.md)'s own | with its session |
| `sessions/<id>.drafts.json` | [What you hadn't sent](commands.md#resuming-a-session) when the session closed, with API keys hidden | once you send it, or with its session |
| `snapshots/<session-id>/` | The [undo snapshots](commands.md#undo), in `kept/` the project's files that [`/undo` removed or replaced](commands.md#what-undo-keeps), a copy of `.env` included, and what undo needs to [finish after a crash](../development.md#the-record-of-a-stopped-undo) | with its session |
| `reviews/<session-id>/` | The reports [`/review`](review.md) saved | with its session |
| `originals/<session-id>/` | The unfiltered results of the calls an [extension's filter](extensions.md) ran on | with its session |
| `logs/trace-<session-id>.jsonl` | [The trace](trace.md) of a session started with `--trace` | with its session |
| `logs/zest.log`, `logs/zest.log.1` | Zest's log. A start that finds it at 10 MiB or more moves it to `zest.log.1`, so the two take at most about 20 MiB | the older one, when the log moves |
| `exports/` | What [`/export`](commands.md#exporting-the-conversation) writes when you name no file | never |
| `extensions/<name>/` | Each extension's `state` folder, with its count and lock files beside it | by `zest extension clear` or `remove` |
| `isolate/<SHA-256 of the project path>` | One small file per project [`--isolate`](isolation.md#recovery-after-a-crash) ran in, listing its `.git` entries, so the next isolated start finds a `.git` a crashed command made. Deleting it only loses that check for the next start | never |
| `command-uses.json` | When you ran each `/` command, setting and skill, for [the list's most used ones](commands.md#the-list-of-commands): names and times, nothing you typed after a name. When Zest can't use it, it says why once and counts nothing. Delete it to start counting again | a use after 30 days, when the next one is written |
| `first-run-notice-shown`, `first-isolated-run-notice-shown`, `env-key-notice-shown`, `chatgpt-plan-notice-shown`, `allowlist-offer-shown` | Empty files that record that a one-time notice was shown. Delete one to see its notice again | never |

**Sessions can hold secrets.** A session holds your prompts, the model's replies and thinking, every command and MCP tool call with its output, the text of every edit and every image attached to a prompt. The output of a call is capped at 64 KiB by default, with the whole of a cut result, up to 32 MiB, in the session's `<id>.output/` folder.

**Sessions are kept until you delete them** with `zest sessions rm <id>`, or until `sessions.retention_days` in the config file expires them. Deleting a session doesn't reach backups or synced copies of the folder.

## Who can read them

- Zest creates these folders with mode 0700, and makes them 0700 at startup when they have wider modes.
- It creates the key files, the ChatGPT sign-in, the MCP token file, session files, saved outputs, drafts, notes, saved prompts, the command counts and the log with mode 0600.
- Resuming a session sets its `<id>.output/` folder and the files in it back to 0700 and 0600.
- It refuses a key file, ChatGPT sign-in, token file or `command-uses.json` that other users can read, and `zest config check` warns when they can read the config file.
- When it can't open the log file or set it to 0600, for example because it is a symbolic link, it says so on stderr and runs with logging off.

## Folders Zest refuses

Zest refuses to start a session when `ZEST_HOME` is the project folder or inside it. Its whole config, the allowlist, autopilot and hooks included, would then come from the project's files, and git could commit the key and the sessions. The same goes for the config folder when `XDG_CONFIG_HOME` puts it there, and for the state folder when `XDG_STATE_HOME` does. The folders Zest picks by default are never refused.

Folders are compared by file identity with links followed, so a link that leads into the project counts as inside. Zest exits with code 2, or refuses `session/new` and `session/resume` with `-32602` in an editor, and names the folder: `ZEST_HOME is /tmp/p/home (which is /private/tmp/p/home), inside the session root /private/tmp/p`. Commands that start no session, such as `zest config`, `zest key` and `zest version`, still work there.

Zest needs `HOME` set, also when `ZEST_HOME` is: without it, every command but `zest version` and `zest help` exits with code 2 and `HOME is not set`. Zest finds your `~/.agents` files, and guards your home folder's dot files under autopilot, through it.

## Lock files and temporary files

These sit next to the files above, or for a moment beside a file in your project:

| File | What it is |
|---|---|
| `config.toml.lock`, `chatgpt-login.json.lock`, `mcp-tokens.json.lock`, `command-uses.json.lock`, `logs/zest.log.lock` | Locks, mode 0600, that stay in place |
| `sessions/<id>.lock` | The lock of a session, held from the moment it opens. Deleted with the session, and by the next start of Zest when the session never got a journal |
| `.config.toml.tmp-*`, `.chatgpt-login.json.tmp-*`, `.mcp-tokens.json.tmp-*`, `.command-uses.json.tmp-*` | A new version of the file while Zest writes it. When Zest is killed, the next write of that file removes the copy left behind, and so does `zest mcp logout` for the tokens. [A key's copy](keys.md) goes with the next `zest key set` or `zest key rm` |
| `prompts/.prompt-<digits>.tmp` | A saved prompt while Zest writes it, mode 0600. When Zest is killed, the next prompt you save or change removes the copy left behind, unless another Zest is saving one at that moment |
| `sessions/.<id>.notes-<digits>` and the like | What an interrupted write of the notes or drafts leaves, mode 0600. Deleted with its session |
| `.<name>.zest-<tag>.tmp`, beside an edited file | An edit's own copy, removed when the session it was interrupted in is resumed |
| `.zest-undo-…`, in the project | [What a stopped `/undo` left](commands.md#undo). **One that ends in `-old` is your version of the file: never delete it** |
