# Zest

Zest is a small, open-source coding agent for the terminal, written in Go. You type a request in your project folder, and Claude works on it through two tools: `bash`, which runs one shell command, and `edit`, which replaces exact text in a file or creates one. Zest shows each command and edit and asks before it runs, and records every action in a session journal, so a crash never runs an action twice and you can resume a session later.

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

## The allowlist is a convenience, not a security boundary

Commands on the allowlist in your config file run without asking, with your permissions. Many common commands run code the project controls: `git status` runs programs set in the repository's `.git/config`, `find -exec` and `rg --pre` run commands, and `make`, `go test` and `npm test` run project code. With accepted edits on, the model can write files that an allowlisted command then runs. `zest config check` warns about entries like these, but its list is incomplete. [The allowlist](docs/reference/config.md#the-allowlist-is-a-convenience-not-a-security-boundary) lists the known traps.

## Supported platforms

- macOS 13 or later, and Linux, on amd64 and arm64.
- Windows only through WSL 2, with the Linux build. There is no native Windows build.

## Where Zest keeps sessions and keys

| What | Linux and WSL | macOS |
|---|---|---|
| Config folder: `config.toml`, the key file `api-key`, `themes/` | `~/.config/zest`, or `$XDG_CONFIG_HOME/zest` | `~/Library/Application Support/zest`, or `$XDG_CONFIG_HOME/zest` |
| State folder: `sessions/`, `logs/zest.log` | `~/.local/state/zest`, or `$XDG_STATE_HOME/zest` | the same folder as the config, or `$XDG_STATE_HOME/zest` |

`ZEST_HOME`, when set to an absolute path, puts everything in that one folder. `zest config path` prints the exact paths on your machine.

Zest creates these folders with mode 0700, and the key file and session files with mode 0600; it refuses a key file that other users can read. A session holds your prompts, the model's replies and thinking, every command with its output (capped at 64 KiB by default), and the text of every edit, so it can hold file contents and any secret that appeared in output. Sessions are kept until you delete them with `zest sessions rm <id>`, or until `sessions.retention_days` in the config file expires them. Deleting a session doesn't reach backups or synced copies of the folder. See [The API key](docs/reference/keys.md) and [the session journal](docs/reference/journal.md).

## The release check

Each time the interactive UI starts, Zest asks GitHub in the background whether a newer release exists, and when one does, shows one line inside the UI as soon as the answer arrives. It sends one request to `api.github.com` with no version, identifier or key, gives up after 3 seconds, and never downloads or installs anything. It never runs with `--print`. GitHub learns your IP address and that you run Zest. Apart from the model endpoint, it is Zest's only network request.

To turn it off, set this in the config file, `config.toml` in the config folder:

```toml
schema_version = 1

[updates]
check = false
```

It is also off whenever `CI` or `GITHUB_ACTIONS` is set. See [The release check](docs/reference/release.md).

## Documentation

[docs/README.md](docs/README.md) lists every page. Start with [Getting started](docs/guides/getting-started.md), look up a command, flag or exit code in [Commands](docs/reference/commands.md), and every setting in [The config file](docs/reference/config.md). [Development](docs/development.md) covers building Zest, checking a change and releasing.

## License

MIT. See [LICENSE](LICENSE).
