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

Zest is a fully customizable, provider-agnostic, open-source AI coding agent for your terminal. Bring any cloud or local LLM, extend its capabilities with WebAssembly [extensions](docs/reference/extensions.md), and tailor its look and behavior to your workflow with your own [themes](docs/reference/themes.md), shortcuts and commands. You approve what it runs, can take its changes back, and can have them reviewed by an adversarial reviewer. It works with Anthropic's Claude models, OpenAI's GPT models, Google's Gemini models and xAI's Grok models, and with [any other server](docs/reference/other-servers.md) that speaks OpenAI's Responses or Chat Completions API: models on your own computer through a program such as Ollama or LM Studio, or hundreds more through a gateway such as OpenRouter. You type a request in your project folder, and the model works on it through tools:

- `bash` runs a shell command. One that keeps running, such as a dev server, can stay in the background while the model works.
- `edit` changes or creates a file.
- `read` and `search` look through the project's files, and `explore` hands a question about the project to a read-only helper.
- `skill` loads a [skill](docs/reference/skills.md), a folder of instructions for one task.
- With Anthropic, OpenAI and Grok, the provider's own tools [search the web and read a web page](docs/reference/web.md).
- [MCP servers](docs/reference/mcp.md), [command tools](docs/reference/command-tools.md) and [extensions](docs/reference/extensions.md) add more.

It runs on macOS 13 or later and on Linux, on amd64 and arm64. On Windows it runs only inside WSL 2, with the Linux build; there is no native Windows build.

- **You approve commands and edits.** Each one is shown exactly as it will run and waits for your answer, unless it is on your allowlist or you turn on [autopilot](docs/reference/autopilot.md), which runs almost everything. Reading and searching files inside the project doesn't ask, except for names that look like secrets, such as `.env`; nor does web search ([Getting started](docs/guides/getting-started.md)).
- **Sessions survive a crash.** A journal records every action, so `zest --continue` or `zest --resume <id>` picks a session up without running anything twice ([Getting started](docs/guides/getting-started.md#sessions-and-resuming)).
- **Scriptable.** `zest --print` runs once without the full-screen UI, and `--output jsonl` prints a stable, versioned event stream ([JSONL output](docs/reference/jsonl.md)). `zest --print "/review"` reviews a change in a pipeline ([`/review`](docs/reference/review.md#with---print)).
- **In your editor.** `zest acp` is an Agent Client Protocol (version 2) agent, so an editor that speaks ACP, such as Zed, can run Zest and ask you to approve its actions there ([Editors over ACP](docs/reference/acp.md)).
- **Optional container isolation.** `zest --isolate` runs each `bash` command without asking, in a new Docker or Podman container that sees only the project folder and has no network. A command can still change any file in the project, and edits still ask ([Container isolation](docs/reference/isolation.md)).
- **Review.** `/review` has one adversarial reviewer try to break your change, commits and uncommitted work together, or one file such as a plan, and shows a numbered report ([Review](docs/reference/review.md)).
- **Agents.** `/agent <name> <task>` runs an agent you wrote, such as one that checks logs, in a conversation of its own and brings back its answer ([Agents](docs/reference/agent.md)).
- **Saved prompts.** `/prompts` puts a prompt you use often into the input, ready to send ([Commands](docs/reference/commands.md#your-saved-prompts)).
- **Themes.** Theme files set the UI's colors, its marks, the look of answers, lists and reports and what stands where, `zest theme add` takes one from somebody else, and the UI reads the same without color ([Themes](docs/reference/themes.md)).

Zest runs commands with your operating-system account's permissions, and your project folder is not a sandbox. Read [the security model](docs/security.md) before you approve commands or use autopilot.

## Before you install

- **An API key, or a sign-in.** With OpenAI you can use [your ChatGPT plan](docs/reference/openai.md#your-chatgpt-plan) by signing in with your browser. Otherwise Zest calls the model with your own key: an Anthropic API key, which you create in the [Anthropic Console](https://console.anthropic.com), an OpenAI API key, which you create on [OpenAI's platform](https://platform.openai.com/api-keys) ([OpenAI](docs/reference/openai.md)), or a Gemini API key, which you create in [Google AI Studio](https://aistudio.google.com/apikey). With Gemini, use a key with billing: on the free tier Google uses what you send, and people may read it ([Google Gemini](docs/reference/gemini.md#use-a-paid-key)). [Grok (xAI)](docs/reference/grok.md) takes a key of its own. [Another server](docs/reference/other-servers.md) takes its address, and a key if it needs one.
- **Every request costs money,** except to a model on your own computer; with your ChatGPT plan it uses up the plan instead. The default model is Claude Opus 5.6 with Anthropic ([prices](https://claude.com/pricing#api)), GPT-6.2 Sol with OpenAI ([prices](https://openai.com/api/pricing/)) and Gemini Helium with Google ([prices](https://aistudio.google.com/docs/pricing)). **There is no spending limit unless you set one:** `zest config set agent.max_run_cost_usd 20` stops each run once it has cost $20. [What it costs](docs/guides/providers.md#what-it-costs) says what a run is and when the limit can't stop one, and compares the providers.
- **`bash`, `curl` and `tar`.** Zest runs the model's commands with `bash`; the install script needs `curl`, `tar`, and `sha256sum` or `shasum`. macOS and most Linux systems have them. `/undo` needs `git`.

## Install

On macOS or Linux, amd64 or arm64 (on Windows, inside WSL 2):

```sh
curl -fsSL https://github.com/bezmoradi/zest/releases/latest/download/install.sh | sh
```

The script checks the download's SHA-256 and installs `zest` into `~/.local/bin`, without sudo. When that folder isn't on your `PATH`, as on a new Mac, it prints an `export PATH=...` line: add it to your shell's profile, `~/.zshrc` for zsh (the macOS default) or `~/.bashrc` for bash, then open a new terminal before you run `zest`. [Installation](docs/guides/install.md) covers [completing commands with Tab](docs/guides/install.md#complete-commands-with-tab), another install folder, building from source, updating, and checking a release's attestation.

## Quick start

Start Zest in your project folder:

```sh
cd ~/projects/my-app && zest
```

The first time, with no API key, it opens a welcome screen: pick the provider, such as Anthropic or OpenAI, or a server of your own, paste its API key or, with OpenAI, sign in with your browser (a pasted key shows only `********` and a count of its characters; Ollama needs none), pick the default model from a list, and the session opens. Zest stores the key in plain text in its key file, readable only by your account (`zest config path` shows where). The session then shows, once, a notice that Zest isn't a sandbox; [Installation](docs/guides/install.md#first-run) lists the rest. To skip the welcome screen, store the key first with `zest key set`, or set `ANTHROPIC_API_KEY`; for OpenAI, run `zest config set provider.name openai` before either, and its variable is `OPENAI_API_KEY`.

Type a request, such as `add a --verbose flag to the CLI`, and press Enter. For each command or edit, Zest shows exactly what will run and waits for `Y` or Enter (run it) or `N` (don't). `/help` lists the session's commands, and `/settings` shows the settings and changes them; you can also type a setting's name, as in `/model`. Ctrl+D on an empty line exits.

`/diff` shows what your last task changed, line by line. `/undo` takes back the changes it made to the project's files, except files git ignores. It can't take back what a command did anywhere else, so commit or stash your work first.

To run once, from a script or another program, without the full-screen UI:

```sh
zest --print "summarize what this project does"
```

[Getting started](docs/guides/getting-started.md) walks through a first task from start to finish, then approvals, the allowlist, autopilot, `--print` and resuming. In the session, `/zest` leads you through that task, and `/zest <question>` answers a question about Zest.

## Documentation

[docs/README.md](docs/README.md) lists every page. The ones to start with:

- [The security model](docs/security.md): what Zest can do as you, and what counts as a security bug.
- [Installation](docs/guides/install.md): install or build Zest, check a release, store the key, update.
- [Getting started](docs/guides/getting-started.md): a first task, approvals, the allowlist and resuming.
- [What to use when](docs/guides/what-to-use.md): from what you want to do to the feature for it.
- [Choosing a provider, and what it costs](docs/guides/providers.md): the providers side by side, and setting a limit.
- [Troubleshooting](docs/guides/troubleshooting.md): from what you see to the first check.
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
