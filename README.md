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

Zest runs commands with your operating-system account's permissions, and your project folder is not a sandbox. Read [the security model](docs/security.md) before you approve commands or use `--yes`.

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

## Documentation

[docs/README.md](docs/README.md) lists every page:

- [The security model](docs/security.md): what Zest can do with your permissions, what `--yes` and the allowlist skip, what counts as a security bug, and the one request Zest makes besides the model.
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
