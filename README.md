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

Zest is a small, open-source coding agent for the terminal, written in Go. It works with Anthropic's Claude models, OpenAI's GPT models, Google's Gemini models and xAI's Grok models, with hundreds more through [OpenRouter](docs/reference/openrouter.md) or [Vercel AI Gateway](docs/reference/vercel.md), and with models on your own computer through [Ollama](docs/reference/ollama.md). You type a request in your project folder, and the model works on it through tools:

- `bash` runs a shell command. One that keeps running, such as a dev server, can stay in the background while the model works.
- `edit` changes or creates a file.
- `read` and `search` look through the project's files, and `explore` hands a question about the project to a read-only helper.
- `skill` loads a [skill](docs/reference/skills.md), a folder of instructions for one task.
- The provider's own tools [search the web, except with Google Gemini and Ollama, and, with Anthropic, OpenAI and Grok, read a web page](docs/reference/web.md).
- [MCP servers](docs/reference/mcp.md), [command tools](docs/reference/command-tools.md) and [extensions](docs/reference/extensions.md) add more.

It runs on macOS 13 or later and on Linux, on amd64 and arm64. On Windows it runs only inside WSL 2, with the Linux build; there is no native Windows build.

- **You approve commands and edits.** Each one is shown exactly as it will run and waits for your answer, unless it is on your allowlist or you turn on autopilot, which still asks for risky ones. Reading and searching files inside the project doesn't ask, except for names that look like secrets, such as `.env`; nor does web search ([Getting started](docs/guides/getting-started.md)).
- **Sessions survive a crash.** A journal records every action, so `zest --continue` or `zest --resume <id>` picks a session up without running anything twice ([Getting started](docs/guides/getting-started.md#sessions-and-resuming)).
- **Scriptable.** `zest --print` runs once without the full-screen UI, and `--output jsonl` prints a stable, versioned event stream ([JSONL output](docs/reference/jsonl.md)). `zest --print "/review"` reviews a change in a pipeline ([`/review`](docs/reference/review.md#with---print)).
- **In your editor.** `zest acp` is an Agent Client Protocol (version 2) agent, so an editor that speaks ACP, such as Zed, can run Zest and ask you to approve its actions there ([Editors over ACP](docs/reference/acp.md)).
- **Optional container isolation.** `zest --isolate` runs each `bash` command without asking, in a new Docker or Podman container that sees only the project folder and has no network. A command can still change any file in the project, and edits still ask ([Container isolation](docs/reference/isolation.md)).
- **Review.** `/review` has one adversarial reviewer try to break your uncommitted work or your branch, and shows a numbered report ([Review](docs/reference/review.md)).
- **Agents.** `/agent <name> <task>` runs an agent you wrote, such as one that checks logs, in a conversation of its own and brings back its answer ([Agents](docs/reference/agent.md)).
- **Saved prompts.** `/prompts` puts a prompt you use often into the input, ready to send ([Commands](docs/reference/commands.md#your-saved-prompts)).
- **Themes.** Theme files set the UI's colors, and the UI reads the same without color ([Themes](docs/reference/themes.md)).

Zest runs commands with your operating-system account's permissions, and your project folder is not a sandbox. Read [the security model](docs/security.md) before you approve commands or use autopilot.

## Before you install

- **An API key, or a sign-in.** With OpenAI you can use [your ChatGPT plan](docs/reference/openai.md#your-chatgpt-plan), and OpenRouter can [make a key for Zest](docs/reference/openrouter.md#sign-in-with-your-browser), both by signing in with your browser. Otherwise Zest calls the model with your own key: an Anthropic API key, which you create in the [Anthropic Console](https://console.anthropic.com), an OpenAI API key, which you create on [OpenAI's platform](https://platform.openai.com/api-keys) ([OpenAI](docs/reference/openai.md)), or a Gemini API key, which you create in [Google AI Studio](https://aistudio.google.com/apikey). With Gemini, use a key with billing: on the free tier Google uses what you send, and people may read it ([Google Gemini](docs/reference/gemini.md#use-a-paid-key)). [OpenRouter](docs/reference/openrouter.md), [Vercel AI Gateway](docs/reference/vercel.md) and [Grok (xAI)](docs/reference/grok.md) each take a key of their own, and [Ollama](docs/reference/ollama.md) needs none.
- **Every request costs money,** except to a model on your own computer; with your ChatGPT plan it uses up the plan instead. The account the key belongs to pays for every token Zest sends and receives, at the model's price. The default model is Claude Opus 5.6 with Anthropic ([prices](https://claude.com/pricing#api)), GPT-6.2 Sol with OpenAI ([prices](https://openai.com/api/pricing/)) and Gemini Helium with Google ([prices](https://aistudio.google.com/docs/pricing)), and there is no spending limit unless you set one: `zest config set agent.max_run_cost_usd 20` stops each run once it has cost $20, which its last request can go slightly over. The limit can't stop a run on your ChatGPT plan or with Ollama, which report no cost. A run is one prompt you send and all the work the model does for it, so a session of several prompts can cost more than that. `/status` shows what a session has cost so far, and with `--print` a run that reaches a limit ends with exit code 4.
- **`bash`, `curl` and `tar`.** Zest runs the model's commands with `bash`; the install script needs `curl`, `tar`, and `sha256sum` or `shasum`. macOS and most Linux systems have them. `/undo` needs `git`.

## Install

On macOS or Linux, amd64 or arm64 (on Windows, inside WSL 2):

```sh
curl -fsSL https://github.com/bezmoradi/zest/releases/latest/download/install.sh | sh
```

The script checks the download's SHA-256 and installs `zest` into `~/.local/bin`, without sudo. When that folder isn't on your `PATH`, as on a new Mac, it prints an `export PATH=...` line: add it to your shell's profile, `~/.zshrc` for zsh (the macOS default) or `~/.bashrc` for bash, then open a new terminal before you run `zest`. [Installation](docs/guides/install.md) covers another install folder, building from source, updating, and checking a release's attestation.

## Quick start

Start Zest in your project folder:

```sh
cd ~/projects/my-app
zest
```

The first time, with no API key, it opens a welcome screen: pick the provider, such as Anthropic, OpenAI or OpenRouter, paste its API key or, with OpenAI and OpenRouter, sign in with your browser (a pasted key shows only `********` and a count of its characters; Ollama needs none), pick the default model from a list, and the session opens. Zest stores the key in plain text in its key file, readable only by your account (`zest config path` shows where). The session then shows, once, a notice that Zest isn't a sandbox; [Installation](docs/guides/install.md#first-run) lists the rest. To skip the welcome screen, store the key first with `zest key set`, or set `ANTHROPIC_API_KEY`; for OpenAI, run `zest config set provider.name openai` before either, and its variable is `OPENAI_API_KEY`.

Type a request, such as `add a --verbose flag to the CLI`, and press Enter. For each command or edit, Zest shows exactly what will run and waits for `y` or Enter (run it) or `n` (don't). `/help` lists the session's commands, and `/settings` shows the settings and changes them; you can also type a setting's name, as in `/model`. Ctrl+D on an empty line quits.

`/undo` takes back the changes your last task made to the project's files, except files git ignores. It can't take back what a command did anywhere else, so commit or stash your work first.

To run once, from a script or another program, without the full-screen UI:

```sh
zest --print "summarize what this project does"
```

[Getting started](docs/guides/getting-started.md) walks through a first session, approvals, the allowlist, autopilot, `--print` and resuming.

## Documentation

[docs/README.md](docs/README.md) lists every page. The ones to start with:

- [The security model](docs/security.md): what Zest can do as you, and what counts as a security bug.
- [Installation](docs/guides/install.md): install or build Zest, check a release, store the key, update.
- [Getting started](docs/guides/getting-started.md): a first session, approvals, the allowlist and resuming.
- [Zest in a pipeline](docs/guides/pipeline.md): run Zest in CI, with a script to copy.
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
