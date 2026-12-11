<h1 align="center">⚙️ Engineered, Not Vibe Coded</h1>

<p align="center">
  <img src="https://img.shields.io/badge/Engineered-not%20vibe%20coded-blue?style=for-the-badge" alt="Engineered, not vibe coded">
</p>

## #1 STOP VIBE CODING <img src="https://img.shields.io/badge/Merged-8957e5?style=flat-square&logo=git&logoColor=white" alt="Merged">

```diff
- vibe coded: shipped because it compiled
+ engineered: designed, reviewed, documented
```

<sub>✅ Approved by human reviewers · All checks passed</sub>

# Zest

Zest is a small, open-source coding agent for the terminal, written in Go. You type a request in your project folder, and Claude works on it through two tools: `bash`, which runs one shell command, and `edit`, which replaces exact text in a file or creates one. Zest shows each command and edit and asks before it runs, and records every action in a session journal, so a crash never runs an action twice and you can resume a session later.

It runs on macOS 13 or later and on Linux, on amd64 and arm64. On Windows it runs only inside WSL 2, with the Linux build; there is no native Windows build.

- **You approve every action.** Each command and edit is shown exactly as it will run and waits for your answer, unless you put it on the allowlist or turn on accepted edits ([Getting started](docs/guides/getting-started.md)).
- **Sessions survive a crash.** A journal records every action, so `zest --continue` or `zest --resume <id>` picks a session up without running anything twice ([Getting started](docs/guides/getting-started.md#sessions-and-resuming)).
- **Scriptable.** `zest --print` runs once without the full-screen UI, and `--output jsonl` prints a stable, versioned event stream ([JSONL output](docs/reference/jsonl.md)).
- **Optional container isolation.** `zest --isolate` runs each `bash` command in a new Docker or Podman container that sees only the project folder and has no network ([Container isolation](docs/reference/isolation.md)).
- **Themes.** Theme files set the UI's colors, and the UI reads the same without color ([Themes](docs/reference/themes.md)).

## Install

On macOS or Linux, amd64 or arm64 (on Windows, inside WSL 2):

```sh
curl -fsSL https://github.com/bezmoradi/zest/releases/latest/download/install.sh | sh
```

The script checks the download's SHA-256 and installs `zest` into `~/.local/bin`, without sudo. Zest runs the model's commands with `bash`, so `bash` must be installed. [Installation](docs/guides/install.md) covers another install folder, building from source, updating, and checking a release's attestation.

## Quick start

Store your Anthropic API key once; `zest key set` reads it from the terminal without echo. Instead, you can set `ANTHROPIC_API_KEY`.

```sh
zest key set
```

Zest has no undo, so commit or stash your work first. Then start Zest in your project folder:

```sh
cd ~/projects/my-app
zest
```

Type a request, such as `add a --verbose flag to the CLI`, and press Enter. For each command or edit, Zest shows exactly what will run and waits for `y` or Enter (run it) or `n` (don't). `/help` lists the session's commands; Ctrl+D on an empty line quits.

To run once, from a script or another program, without the full-screen UI:

```sh
zest --print "summarize what this project does"
```

[Getting started](docs/guides/getting-started.md) walks through a first session, approvals, the allowlist, accepted edits, `--print` and resuming.

## The security model

Zest prints this on its first run:

> Zest runs commands and edits files with the permissions of your operating-system account. Your project folder is only where commands start; it is not a sandbox. Commands can read other files, use the network, and reach anything your account can, and a command can leave a process running after Zest stops it. Review each command before you approve it. The allowlist and --yes skip that review. For stronger isolation, use zest --isolate, or run Zest inside a container or virtual machine.

What that means in practice:

- **Zest asks before each command and each edit**, except a command on your allowlist, an edit inside the project while accepted edits are on, and every call under `--yes`. The allowlist and `--yes` skip your review, like accepted edits do for edits. Under `--isolate`, `bash` commands run in a container without asking; edits still ask.
- **`--yes` runs everything the model asks for, as you.** Never run `zest --yes` on input you don't control, such as issue or pull request text in CI: it is the same as running that text as a script, with your key readable.
- **There is no undo.** Zest can't take back an approved command or edit, and under `--isolate` a command can still change or delete any file in the project. Commit or stash before you start.
- **Stopping a command doesn't reach everything.** On timeout or Ctrl+C, Zest stops the command's process group, but on your machine a process that leaves the group, for example by calling `setsid()` as daemons do, keeps running.
- **Protected paths always ask**, even with accepted edits on: `.git`, `.github/workflows/`, `Makefile`, `package.json`, Zest's own folders and [a few more](docs/guides/getting-started.md#accepted-edits).
- **Project content is untrusted.** Files, `AGENTS.md` and command output go to the model and can carry instructions meant to mislead it; they can't change what Zest asks you. Zest never reads a `.env` file or any Zest config from the project.
- **The API key.** Zest keeps the key out of the environment of every command it runs. The key file is plain text, though: any program running as you can read it, including a command you approve.

An approved command doing harm is how Zest works. These are security bugs:

- a command or edit that runs without your approval, outside the allowlist, accepted edits, `--isolate` and `--yes`;
- an approval prompt that shows something other than what runs, such as text hidden by escape sequences, look-alike characters or duplicate JSON keys;
- terminal control sequences from the model, a file or command output reaching your terminal unsanitized, for example OSC 52 clipboard writes;
- the API key appearing in a command's environment, a log, a session journal, the output or an error;
- Zest reading a `.env` file or any configuration from the project folder;
- a network request other than to the model endpoint and the release check, or a release check that sends more than the bare request;
- a crash-recovery path that runs a command a second time.

[Container isolation](docs/reference/isolation.md) explains what `--isolate` does and doesn't contain, and [Install](docs/guides/install.md#check-a-release-first) how to check that a release came from this repository's release workflow.

Two more things to know:

- **The allowlist is a convenience, not a security boundary.** Commands on the allowlist in your config file run without asking, with your permissions. Many common commands run code the project controls: `git status` runs programs set in the repository's `.git/config`, `find -exec` and `rg --pre` run commands, and `make`, `go test` and `npm test` run project code. With accepted edits on, the model can write files that an allowlisted command then runs. `zest config check` warns about entries like these, but its list is incomplete. [The allowlist](docs/reference/config.md#the-allowlist-is-a-convenience-not-a-security-boundary) lists the known traps.
- **The release check is Zest's only request apart from the model endpoint.** Each time the interactive UI starts, Zest asks `api.github.com` in the background whether a newer release exists, with no version, identifier or key, and never with `--print`. GitHub learns your IP address and that you run Zest. Set `updates.check = false` in the config file to turn it off; it is also off whenever `CI` or `GITHUB_ACTIONS` is set. See [The release check](docs/reference/release.md).

Your config, key and sessions live in folders only your account can read; a session holds your prompts, the model's replies, every command's output and every edit, so it can hold secrets. [Where Zest keeps its files](docs/reference/files.md) gives the paths and how long sessions are kept.

## Documentation

[docs/README.md](docs/README.md) lists every page:

- [Installation](docs/guides/install.md): install a release or build from source, check a release's attestation, store the API key, updates and uninstalling.
- [Getting started](docs/guides/getting-started.md): a first session, approvals, the allowlist, accepted edits, sessions and resuming, `--print` and isolated commands.
- [Commands](docs/reference/commands.md): every command, flag, slash command, approval key, exit code and environment variable.
- [The config file](docs/reference/config.md): every key in `config.toml`, `zest config`, and the allowlist with its caveats.
- [Where Zest keeps its files](docs/reference/files.md): the config and state folders, their modes, and what a session holds.
- [Container isolation](docs/reference/isolation.md): what `--isolate` needs, what each command gets, and what it doesn't cover.
- [Development](docs/development.md): build Zest, check a change, run the Proctor specifications, and release.

## Author

This project is maintained by [Bez Moradi](https://github.com/bezmoradi).

## License

Zest is licensed under [MIT](LICENSE).
