# Changelog

What changed for Zest's users in each release, newest first. Each release starts with a heading `## <version> (<date>)`, and an entry that breaks something users rely on, such as a flag, a config key, an exit code, the JSON Lines output or the journal format, starts with **Breaking:** and says what users need to do. A change merged after the last release goes under `## Unreleased` at the top; the pull request that raises `VERSION` renames that heading to the new release. The release notes take the release's section from this file, and `make check` fails when the newest release isn't the `VERSION` in `cmd/zest/version.go`.

## Unreleased

- Every command Zest runs for Claude, `bash` calls, command tools and hooks alike, and inside the `--isolate` container too, gets `AGENT=zest` and `ZEST=1` in its environment, replacing any value you had, so a script can tell an agent runs it. See [the environment of the commands Zest runs](docs/reference/commands.md#the-environment-of-the-commands-zest-runs).
- With accepted edits on, an edit to `AGENTS.md` in any folder, or to anything under `.agents/`, now asks first like the other protected paths. Zest reads these files into later sessions, so one bad edit could otherwise plant standing instructions or skills without you seeing it.
- A run where anything ran without asking ends with one line saying what and why, such as `ran without asking: 3 commands (allowlist), 2 edits (accept edits)`, in the session and on stderr in `--print`, so an allowlist entry or `--yes` that lets more through than you meant is easy to notice.
- [Command tools](docs/reference/command-tools.md) and [hooks](docs/reference/hooks.md), both set only in your own config file. A `[[tools]]` entry gives Claude a tool with your name, description and named inputs that runs your command without a shell, each input as one whole argument, after the same approval as a `bash` call. A `[[hooks]]` entry runs a command when Claude finishes a reply (`turn_end`), where a non-zero exit sends Claude back to work with the hook's output at most 3 times, or before a tool call is approved (`before_tool`), where a non-zero exit, or a hook that couldn't run, blocks the call without asking. Hooks get the event as JSON on stdin with Claude Code's field names; the session, `--print`, `--output jsonl` (a new `hook_run` record) and the journal show each run.
- You can show Claude [images](docs/reference/images.md): paste one from the clipboard with Ctrl+V, drop an image file into the terminal, write `@path` or a path in the prompt, or give `--image <file>` with `--print`. Zest sends PNG, JPEG, GIF and WebP images, scales a PNG, JPEG or GIF that is too big for the API down, refuses a WebP that is, and keeps each image in the session journal so resuming sends it again.
- The session draws the Markdown in Claude's answers as they stream in: headings, bold, italics, inline code, code blocks, nested lists, block quotes, horizontal rules and links. Fenced code blocks that name a language are colored per token with the theme's colors. Tables and other Markdown stay as written; `--print` and JSON Lines output keep the raw Markdown.
- An allowlisted `git` command runs with git's hooks, file-system monitor, lazy fetching and implicit bare repositories turned off, and asks first when the repository's own git config sets anything but a few harmless keys. Commands that run on your machine also get `GIT_EDITOR=false` and `GIT_SEQUENCE_EDITOR=false`, so `git commit` without `-m` fails at once instead of waiting for an editor until the timeout.
- The session notifies you when it waits for your approval or has finished a run, while its window isn't focused: a desktop notification in kitty, Ghostty, foot, iTerm2 and WezTerm, and the terminal bell elsewhere, inside tmux included. `ui.notify = "bell"` always rings the bell, and `"off"` turns it off ([Desktop notifications](docs/reference/config.md#desktop-notifications)).
- Zest supports [MCP servers](docs/reference/mcp.md) set up in your config file: programs it starts and remote servers it signs in to (`zest mcp login`), whose tools Claude sees as `<server>__<tool>`, all of them or those a server's `tools` list names. Every MCP call asks first, with *always allow this tool* remembered in `permissions.allow_mcp_tools`; under `--isolate` MCP is off. `zest mcp list` shows each server and its tools.
- `zest update` installs the newest release over the `zest` you run: it downloads the archive for your machine and the release's `SHA256SUMS` from GitHub, checks them as the install script does, and replaces the binary in place, or prints the install command when it can't write in its folder. The notice of a newer release now says to type `/update` or run `zest update`.
- Zest supports [Agent Skills](docs/reference/skills.md): it finds skills in `~/.agents/skills/` and the project's `.agents/skills/`, tells the model each one's name and description, and lets it load a skill's instructions and files with a new `skill` tool that only reads, so it doesn't ask. `/skills` lists what was found and any problem; your skill wins over a project's skill of the same name.
- Quitting the session prints `Continue: zest --resume <id>` as the last line when the session was saved.
- `/update` in the session installs the newest release, as `zest update` does, without leaving the session.
- Typing `/` during a run opens the command list too, with a note that the commands are available when Claude finishes.
- A resumed session shows its first prompt as you typed it, without the `AGENTS.md` text and skills list Zest sent in front of it.
- `zest setup` asks, one question at a time, for the API key, the default model (Claude Opus 5.5, Sonnet 5.5 or Haiku 5.5, with their prices), the spending limit per run and the effort level, and writes each answer you change. Plain `zest` on a terminal with no API key offers to run it instead of only failing.
- `zest config set <key> <value>` sets one key in the config file, with the same checks as loading, keeping every other byte of the file, comments included.
- `/model save` in the session makes the session's current model the default for new sessions, by writing it as `model.id`.
- In the session, a command that succeeds no longer prints its first 6 output lines: its result line counts them instead, such as `exit 0 · 214 lines`. A command that fails, times out or is stopped shows its last 6 output lines, where the error usually is, instead of the first 6. Claude still gets the whole output.
- Replies from Claude Sonnet 5.5 and Claude Haiku 5.5 are now counted at their own list prices, Haiku's higher prices for prompts over 100,000 tokens included, instead of at the highest price Zest knows, which made runs on them reach `agent.max_run_cost_usd` too early.
- Typing `/` in the session lists every slash command with its description; typing filters the list, Up and Down select, Tab completes and Enter runs the command or fills in one that needs an argument.
- Up and Down recall earlier prompts from this folder's saved sessions, and Down brings back what you were typing.
- Enter during a run queues the prompt, shown above the input, and sends it when the run ends; Up takes it back, and a run that is stopped or fails puts it back in the input.
- Esc stops a run, like the first Ctrl+C, and closes the command list; it never quits.
- A paste of more than 3 lines or 800 characters shows as one `[pasted text, N lines]` chip that Backspace deletes whole; the full text is still sent.
- `/export [<file>]` writes the conversation as Markdown, by default to `zest-<session-id>.md`, and never overwrites a file.
- `--effort <level>` sets the effort level for one invocation, and `/effort <level>` changes it in the session from the next request.
- After a slash command, the cursor is back in the input box at once, and resizing the window no longer leaves a growing blank gap above the input box.
- `/help` wraps a long description onto the next line instead of cutting it off, and `zest --help` fits each line in 80 columns, opening with its one-line summary.
- The startup banner no longer repeats the model and folder the status line shows.

## 0.1.0 (2026-12-11)

- First release, for macOS 13 or later and Linux on amd64 and arm64, and on Windows inside WSL 2 with the Linux build.
- `zest` sends your request to Claude and runs the model's `bash` and `edit` calls only after you approve each one, unless you put a command on the allowlist or turn on accepted edits.
- A session journal records every action, so `zest --continue` and `zest --resume <id>` pick a session up after a crash without running anything twice.
- `zest --print` runs once without the full-screen UI, and `--output jsonl` prints a versioned event stream.
- `zest --isolate` runs each `bash` command in a new Docker or Podman container that sees only the project folder and has no network.
- Theme files set the UI's colors.
