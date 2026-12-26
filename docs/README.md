# Zest documentation

Guides say how to do a task; reference pages list every option for lookup.

- [README](../README.md): what Zest is, supported platforms, the install command, and a quick start.
- [The security model](security.md): what Zest can do with your permissions, what autopilot and the allowlist skip, what counts as a security bug, and which network requests Zest makes.
- [Changelog](../CHANGELOG.md): what changed for users in each release, breaking changes marked.

## Guides

- [Installation](guides/install.md): install a release or build from source, check a release's attestation, store the API key, the first run, updates and the release check, and uninstalling.
- [Getting started](guides/getting-started.md): a first session, approving commands and edits, the allowlist, autopilot, sessions and resuming, `--print`, and isolated commands.
- [Zest in a pipeline](guides/pipeline.md): a script and a GitHub Actions workflow to start from, what may run without a person, limits, exit codes, `/review` on a pull request, and pull requests from people you don't trust.

## Reference

- [Commands](reference/commands.md): every command, flag, slash command, approval key, exit code and environment variable.
- [Autopilot](reference/autopilot.md): what autopilot asks about and what it runs, command by command.
- [The config file](reference/config.md): every key in `config.toml`, strict loading, `zest config`, and the allowlist with its caveats.
- [Where Zest keeps its files](reference/files.md): the config and state folders, their modes, what a session holds and how long it is kept, and which instruction files Zest reads.
- [The API key](reference/keys.md): each provider's key file and variable, the system keychain, `key_source`, and `zest key`.
- [Container isolation](reference/isolation.md): what `--isolate` needs, what each command gets, the image, and what isolation doesn't cover.
- [Command tools](reference/command-tools.md): tools you define in your config, with a description, named inputs and a command that runs without a shell after approval.
- [Hooks](reference/hooks.md): commands from your config that run before a tool call, after one, or when the model finishes a reply, what they get on stdin, and how they block a call, add to its result or send the model back.
- [The read tool](reference/read.md): how the model reads files and folders, the line and size limits, images, and which reads ask, which don't and which are refused.
- [The search tool](reference/search.md): how the model finds files by name and text in files, what it skips, its result limits, and which searches ask.
- [Background shells](reference/background-shells.md): commands the model leaves running, such as a dev server, and how their output is read, capped and stopped.
- [Google Gemini](reference/gemini.md): using Google's Gemini models, why to use a paid key, their prices and effort levels, and what differs.
- [Grok (xAI)](reference/grok.md): using xAI's Grok models, what they cost, and what differs.
- [Ollama](reference/ollama.md): using models on your own computer, giving them enough context, and what each message about Ollama means.
- [OpenRouter](reference/openrouter.md): using the models of many companies with one key, what they cost, and where your prompts go.
- [Vercel AI Gateway](reference/vercel.md): the same through Vercel's gateway.
- [OpenAI](reference/openai.md): using OpenAI's models instead of Anthropic's, their prices, and how compaction and effort work with them.
- [Builder mode](reference/builder.md): the setting that has the main conversation plan and review while one builder makes every change and runs every check, and what the builder keeps of the session's rules.
- [`/review`](reference/review.md): one adversarial reviewer that tries to break your uncommitted work or your branch, how its serious findings are checked, and the numbered report.
- [The explore tool](reference/explore.md): the read-only helper the model can ask one question about the project, what it can and can't do, its limits, and where it shows.
- [Skills](reference/skills.md): where Zest finds Agent Skills, what the model sees, the `skill` tool, the built-in guide `/zest`, starting a skill yourself as `/<skill>`, `/skills`, and how to add one.
- [Agents](reference/agent.md): files of instructions that `/agent <name> <task>` runs in a conversation of their own: where Zest finds them, how to write one, what one may do, `zest agents list`, and `--print`.
- [Images](reference/images.md): attaching images with Ctrl+V, a dropped file, `@path`, a written path or `--image`, the size limits and scaling, and the clipboard tools.
- [MCP servers](reference/mcp.md): more tools from MCP servers in your config, how each call asks, remote sign-in and `zest mcp`.
- [Extensions](reference/extensions.md): WebAssembly modules you install to filter tool results, check commands and edits, or add tools: installing and confirming their doors, `zest extension`, the config entry, what a session checks at start, and writing one.
- [Editors over ACP](reference/acp.md): `zest acp`, the Agent Client Protocol agent an editor such as Zed runs: sign-in, sessions, prompts, approvals, options and what isn't supported.
- [Themes](reference/themes.md): theme files, `/theme` and `/reload`.
- [JSONL output](reference/jsonl.md): the `--output jsonl` format for scripts, a stable contract, with its [JSON Schema](reference/jsonl.schema.json).
- [Web search and page reading](reference/web.md): the providers' web search and page reading, what you see, what they cost and how to turn them off.
- [The release check](reference/release.md): when Zest asks GitHub for a newer release, what it sends, how to turn it off, and how `zest update` installs a release.
- [The session journal](reference/journal.md): the private file format behind resume and crash recovery.
- [Telemetry](reference/telemetry.md): OpenTelemetry traces and metrics of each run, model request and tool call, sent to a collector you name.
- [The trace file](reference/trace.md): what `--trace` writes for debugging Zest: the exact requests, timings, retries, decisions and MCP messages.

## Working on Zest

- [Contributing](../CONTRIBUTING.md): we accept issues, not pull requests.
- [Development](development.md): build Zest, check a change, run the Proctor specifications, and release.
- [Core contracts](reference/contracts.md): what each value in the core types and ports means.
- [Mechanism register](mechanisms.md): every check and limit Zest adds around the model, and why.
- [Hand checks](hand-checks.md): what the Proctor specifications can't reach, checked by hand before each release.

The rules for changing the code, for people and coding agents alike, are in [AGENTS.md](../AGENTS.md) and the files its table lists: an `AGENTS.md` in each folder with rules of its own, and [`docs/rules/`](rules/) for what holds in several.
