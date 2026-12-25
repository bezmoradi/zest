<h1 align="center">⚙️ Engineered, Not Vibe Coded</h1>

<p align="center">
  <img src="https://img.shields.io/badge/Engineered-not%20vibe%20coded-blue?style=for-the-badge" alt="Engineered, not vibe coded">
</p>

## #1 STOP VIBE CODING

```diff
- vibe coded: shipped because it compiled
+ engineered: designed, reviewed, documented
```

<sub>✅ Approved by human reviewers · All checks passed</sub>

# Zest

Zest is a small, open-source coding agent for the terminal, written in Go. It works with Anthropic's Claude models and, with `provider.name = "openai"`, with OpenAI's GPT models ([OpenAI](docs/reference/openai.md)). You type a request in your project folder, and the model works on it through its tools: `bash`, which runs one shell command, `edit`, which replaces exact text in a file or creates one, `read`, which reads a file or folder, `search`, which finds files by name and text in files, `explore`, which hands one question about the project to a read-only helper, and `skill`, which loads a [skill](docs/reference/skills.md). The provider's own tools let the model search the web and, with Anthropic, read a web page, without asking ([Web search and page reading](docs/reference/web.md)). A command such as a dev server can keep running in the background while the model works, and `shell_output` and `shell_stop` read and stop it. [MCP servers](docs/reference/mcp.md) and [command tools](docs/reference/command-tools.md) in your config file add more. Zest shows each command and edit and asks before it runs, reads and searches files inside the project without asking, and records every action in a session journal, so a crash never runs an action twice and you can resume a session later.

It runs on macOS 13 or later and on Linux, on amd64 and arm64. On Windows it runs only inside WSL 2, with the Linux build; there is no native Windows build.

- **You approve every action.** Each command and edit is shown exactly as it will run and waits for your answer, unless you put it on the allowlist or turn on autopilot; only reading or searching files inside the project doesn't ask ([Getting started](docs/guides/getting-started.md)).
- **Sessions survive a crash.** A journal records every action, so `zest --continue` or `zest --resume <id>` picks a session up without running anything twice ([Getting started](docs/guides/getting-started.md#sessions-and-resuming)).
- **Scriptable.** `zest --print` runs once without the full-screen UI, and `--output jsonl` prints a stable, versioned event stream ([JSONL output](docs/reference/jsonl.md)).
- **In your editor.** `zest acp` is an Agent Client Protocol (version 2) agent, so an editor that speaks ACP, such as Zed, can run Zest and ask you to approve its actions there ([Editors over ACP](docs/reference/acp.md)).
- **Optional container isolation.** `zest --isolate` runs each `bash` command in a new Docker or Podman container that sees only the project folder and has no network ([Container isolation](docs/reference/isolation.md)).
- **Themes.** Theme files set the UI's colors, and the UI reads the same without color ([Themes](docs/reference/themes.md)).

Zest runs commands with your operating-system account's permissions, and your project folder is not a sandbox. Read [the security model](docs/security.md) before you approve commands or use autopilot.

## Before you install

- **An API key.** Zest calls the model with your own key: an Anthropic API key, which you create in the [Anthropic Console](https://console.anthropic.com), or an OpenAI key for [OpenAI's models](docs/reference/openai.md).
- **Every request costs money.** The account the key belongs to pays for every token Zest sends and receives, at the model's price. The default model is Claude Opus 5.6 ($4 / $20 per million input and output tokens), and there is no spending limit unless you set one: `zest config set agent.max_run_cost_usd 20` stops each run at $20. A run is one prompt you send and all the work the model does for it, so a session of several prompts can cost more than that. `/status` shows what a session has cost so far, and a run that reaches a limit ends with exit code 4.
- **`bash`, `curl` and `tar`.** Zest runs the model's commands with `bash`; the install script needs `curl`, `tar`, and `sha256sum` or `shasum`. macOS and most Linux systems have them.

## Install

On macOS or Linux, amd64 or arm64 (on Windows, inside WSL 2):

```sh
curl -fsSL https://github.com/bezmoradi/zest/releases/latest/download/install.sh | sh
```

The script checks the download's SHA-256 and installs `zest` into `~/.local/bin`, without sudo. When that folder isn't on your `PATH`, as on a new Mac, it prints an `export PATH=...` line: add it to your shell's profile, `~/.zshrc` for zsh (the macOS default) or `~/.bashrc` for bash, then open a new terminal before you run `zest`. [Installation](docs/guides/install.md) covers another install folder, building from source, updating, and checking a release's attestation.

## Quick start

The first time you run `zest` with no API key, it opens a welcome screen: pick Anthropic or OpenAI, paste that provider's API key (it shows only `********` and a count of its characters), pick the default model from a list, and the session opens. Zest stores the key in plain text in its key file, readable only by your account (`zest config path` shows where). The session then shows, once, a notice on what Zest can do with your permissions and an offer to allow three common commands with `/allowlist-defaults`; [Installation](docs/guides/install.md#first-run) lists the rest. `/settings` in a session lists every setting and changes it, and you can type a setting's name instead, as in `/model`. Instead, you can store just the key with `zest key set`, or set `ANTHROPIC_API_KEY`, which skips the welcome screen.

`/undo` takes back the file changes your last task made in the project folder, but not what a command did anywhere else, so commit or stash your work first. Then start Zest in your project folder:

```sh
cd ~/projects/my-app
zest
```

Type a request, such as `add a --verbose flag to the CLI`, and press Enter. For each command or edit, Zest shows exactly what will run and waits for `y` or Enter (run it) or `n` (don't). `/help` lists the session's commands; Ctrl+D on an empty line quits.

To run once, from a script or another program, without the full-screen UI:

```sh
zest --print "summarize what this project does"
```

[Getting started](docs/guides/getting-started.md) walks through a first session, approvals, the allowlist, autopilot, `--print` and resuming.

## Documentation

[docs/README.md](docs/README.md) lists every page:

- [The security model](docs/security.md): what Zest can do as you, and what counts as a security bug.
- [Installation](docs/guides/install.md): install or build Zest, check a release, store the key, update.
- [Getting started](docs/guides/getting-started.md): a first session, approvals, the allowlist and resuming.
- [Commands](docs/reference/commands.md): every command, flag, slash command, exit code and variable.
- [The config file](docs/reference/config.md): every key in `config.toml`, and the allowlist's caveats.
- [Where Zest keeps its files](docs/reference/files.md): its folders, their modes, and what a session holds.
- [Container isolation](docs/reference/isolation.md): what `--isolate` needs, gives and doesn't cover.
- [Development](docs/development.md): build Zest, check a change, run the specs, and release.

## Contributing

We accept issues, not pull requests. Report a bug or suggest an idea or an improvement in an issue, and we analyze it and make the change ourselves: [CONTRIBUTING.md](CONTRIBUTING.md) says how.

## Author

This project is maintained by [Bez Moradi](https://github.com/bezmoradi).

## License

Zest is licensed under [MIT](LICENSE).
