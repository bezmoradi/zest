# Zest documentation

Guides say how to do a task; reference pages list every option for lookup.

- [README](../README.md): what Zest is, supported platforms, the install command, and a quick start.
- [The security model](security.md): what Zest can do with your permissions, what autopilot and the allowlist skip, what counts as a security bug, and which network requests Zest makes.
- [Changelog](../CHANGELOG.md): what changed for users in each release, breaking changes marked.

## Guides

- [Installation](guides/install.md): install a release or build from source, check a release's attestation, store the API key, the first run, updates and the release check, and uninstalling.
- [Getting started](guides/getting-started.md): a first task from start to finish, a first session, approving commands and edits, the allowlist, autopilot, sessions and resuming, `--print`, and isolated commands.
- [What to use when](guides/what-to-use.md): from what you want to do to the feature and its first command; how to add a command, a tool, a check or colors to Zest, by asking or by hand; how a skill, an agent, explore, builder mode and `/review` differ, and a command tool, a hook, an MCP server and an extension; the session, `--print`, an editor or CI; and how much to let Zest do.
- [Choosing a provider, and what it costs](guides/providers.md): the providers side by side, where your data goes, what a run is and costs, and setting a limit.
- [Troubleshooting](guides/troubleshooting.md): from what you see to the first check and the fix: starting, the key, the model, why Zest asked or refused, commands, skills, MCP servers, hooks, editors, sessions, and `--clean`.
- [Zest in a pipeline](guides/pipeline.md): a script and a GitHub Actions workflow to start from, what may run without a person, limits, exit codes, `/review` on a pull request, and pull requests from people you don't trust.

## Reference

- [Commands](reference/commands.md): every command, flag, slash command, approval key, exit code and environment variable.
- [Autopilot](reference/autopilot.md): what it runs, what still stops it, and the list of commands that ask.
- [What the model sees, and when](reference/context.md): why the model knows something and how to make it forget it, what each request holds, how long each part stays and costs context, who controls it, what helpers get, and what never goes to the model.
- [The config file](reference/config.md): every key in `config.toml`, strict loading, `zest config`, and the allowlist with its caveats.
- [Where Zest keeps its files](reference/files.md): the config and state folders, their modes, what a session holds and how long it is kept, and which instruction files Zest reads.
- [The API key](reference/keys.md): each provider's key file and variable, the system keychain, `key_source`, and `zest key`.
- [Container isolation](reference/isolation.md): what `--isolate` needs, what each command gets, the image, and what isolation doesn't cover.
- [Command tools](reference/command-tools.md): tools you define in your config, with a description, named inputs and a command that runs without a shell after approval, with a complete example that uses a script.
- [Hooks](reference/hooks.md): commands from your config that run before a tool call, after one, or when the model finishes a reply, how to add one, with a complete example, what they get on stdin, and how they block a call, ask you about it, add to its result or send the model back.
- [The read tool](reference/read.md): how the model reads files and folders, the line and size limits, images, and which reads ask, which don't and which are refused.
- [The search tool](reference/search.md): how the model finds files by name and text in files, what it skips, its result limits, and which searches ask.
- [Background shells](reference/background-shells.md): commands the model leaves running, such as a dev server, and how their output is read, capped and stopped.
- [Google Gemini](reference/gemini.md): using Google's Gemini models, why to use a paid key, their prices and effort levels, and what differs.
- [Grok (xAI)](reference/grok.md): using xAI's Grok models, what they cost, and what differs.
- [Other servers](reference/other-servers.md): using any server that speaks OpenAI's Responses or Chat Completions API, on your computer or elsewhere, with its context size, cost and messages.
- [OpenAI](reference/openai.md): using OpenAI's models instead of Anthropic's, their prices, and how compaction and effort work with them.
- [Builder mode](reference/builder.md): the setting that has the main conversation plan and review while one builder makes every change and runs every check, and what the builder keeps of the session's rules.
- [`/review`](reference/review.md): one adversarial reviewer that tries to break your change or one whole file, how its serious findings are checked, and the numbered report.
- [The ask_user tool](reference/ask-user.md): how the model asks you a question with choices, who can ask, and why an answer allows nothing.
- [The explore tool](reference/explore.md): the read-only helper the model can ask one question about the project, what it can and can't do, its limits, and where it shows.
- [Skills](reference/skills.md): where Zest finds Agent Skills, what the model sees, the `skill` tool, the built-in guide `/zest`, starting a skill yourself as `/<name>`, `/skills`, `zest skills list`, and how to add one, with a complete example.
- [Agents](reference/agent.md): files of instructions that `/agent <name> <task>` runs in a conversation of their own: where Zest finds them, how to write one, what one may do, `zest agents list`, and `--print`.
- [Images](reference/images.md): attaching images with Ctrl+V, a dropped file, `@path`, a written path or `--image`, the size limits and scaling, and the clipboard tools.
- [MCP servers](reference/mcp.md): more tools from MCP servers in your config, how each call asks, turning a server on or off, remote sign-in and `zest mcp`.
- [Extensions](reference/extensions.md): WebAssembly modules you install to filter tool results, check commands and edits, add tools, `/` commands and suggestions, or draw on the screen: installing and confirming their doors, `zest extension`, the config entry, what a session checks at start, and writing one.
- [Editors over ACP](reference/acp.md): `zest acp`, the Agent Client Protocol agent an editor such as Zed runs: sign-in, sessions, prompts, approvals, options and what isn't supported.
- [Themes](reference/themes.md): theme files with colors, marks, the look of answers, lists and reports and what stands where, a theme of your own, sharing one with `zest theme`, `/theme` and `/reload`.
- [JSONL output](reference/jsonl.md): the `--output jsonl` format for scripts, a stable contract, with its [JSON Schema](reference/jsonl.schema.json).
- [Web search and page reading](reference/web.md): the providers' web search and page reading, what you see, what they cost and how to turn them off.
- [The release check](reference/release.md): when Zest asks GitHub for a newer release, what it sends, how to turn it off, and how `zest update` installs a release.
- [The session journal](reference/journal.md): the private file format behind resume and crash recovery.
- [Telemetry](reference/telemetry.md): OpenTelemetry traces and metrics of each run, model request and tool call, sent only to a collector you name, and how to switch it off.
- [The trace file](reference/trace.md): what `--trace` writes for debugging Zest: the exact requests, timings, retries, decisions and MCP messages.

## Working on Zest

- [Contributing](../CONTRIBUTING.md): we accept issues, not pull requests.
- [Development](development.md): build Zest, check a change, run the Proctor specifications, and release.
- [Core contracts](reference/contracts.md): what each value in the core types and ports means.
- [Mechanism register](mechanisms.md): every check and limit Zest adds around the model, and why.
- [Hand checks](hand-checks.md): what the Proctor specifications can't reach, checked by hand before each release.

The rules for changing the code, for people and coding agents alike, are in [AGENTS.md](../AGENTS.md) and the files its table lists: an `AGENTS.md` in each folder with rules of its own, and [`docs/rules/`](rules/) for what holds in several.
