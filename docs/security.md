# The security model

Zest prints this on its first run:

> Zest runs commands and edits files with the permissions of your operating-system account. Your project folder is only where commands start; it is not a sandbox. Commands can read other files, use the network, and reach anything your account can, and a command can leave a process running after Zest stops it. Review each command before you approve it. The allowlist and --yes skip that review. For stronger isolation, use zest --isolate, or run Zest inside a container or virtual machine.

What that means in practice:

- **Zest asks before each command and each edit**, except a command on your allowlist, an edit inside the project while accepted edits are on, and every call under `--yes`. The allowlist and `--yes` skip your review, like accepted edits do for edits. Under `--isolate`, `bash` commands run in a container without asking; edits still ask.
- **Reading a file inside the project doesn't ask.** The `read` tool reads files and folders inside the project without asking, after following links: one that leads outside the project counts as outside. A name that looks like a secret, such as `.env`, `*.pem` or `id_rsa`, asks even inside the project; every read asks when the session root is your home folder or holds it; a path outside the project asks; Zest's own config and state folders, which hold the key file and your sessions, are refused even with `--yes`, except the files where the current session saved the [full output of a cut result](reference/read.md#saved-full-output), which it reads without asking. Under `--isolate` it reads only inside the project and those files. See [The read tool](reference/read.md).
- **Loading a skill doesn't ask.** The `skill` tool only reads files inside the folder of a skill you or the project installed, refusing `..`, absolute paths and links that lead out of it, and sends them to the model; it runs nothing. A skill's scripts run through `bash`, which asks. See [Skills](reference/skills.md).
- **Each MCP call asks first**, except a tool you chose to always allow (`permissions.allow_mcp_tools`), while its server offers it with the same description, schemas and annotations, and every call under `--yes`. MCP servers come only from your config file, and a program server runs as you, outside any sandbox, so under `--isolate` MCP is off. What a server does with a call, and what its tool results tell the model, is up to the server you set up. Remote sign-in tokens are kept in a private file like the key file. See [MCP servers](reference/mcp.md).
- **An editor running `zest acp` is trusted like your config file.** It sends the prompts and answers the approvals, so an editor that allows everything is the same as `--yes`, and the MCP servers it names for a session start as you, as configured ones do, but are never saved. The approval rules stay Zest's: the allowlist, accepted edits, protected paths and the git checks work as in the terminal. See [Editors over ACP](reference/acp.md).
- **`--yes` runs everything the model asks for, as you.** Never run `zest --yes` on input you don't control, such as issue or pull request text in CI: it is the same as running that text as a script, with your key readable.
- **There is no undo.** Zest can't take back an approved command or edit, and under `--isolate` a command can still change or delete any file in the project. Commit or stash before you start.
- **Stopping a command doesn't reach everything.** On timeout or Ctrl+C, Zest stops the command's process group, but on your machine a process that leaves the group, for example by calling `setsid()` as daemons do, keeps running.
- **Protected paths always ask**, even with accepted edits on: `.git`, `.github/workflows/`, `Makefile`, `package.json`, Zest's own folders and [a few more](guides/getting-started.md#accepted-edits).
- **Project content is untrusted.** Files, `AGENTS.md`, the skills in the project's `.agents/skills/` and command output go to the model and can carry instructions meant to mislead it; they can't change what Zest asks you. A project skill never replaces one of yours with the same name, and one that is a link leading outside the project is skipped. Zest never loads a `.env` file or any Zest config from the project into its own settings; the model can read a `.env` file with the `read` tool only after you approve it.
- **The API key.** Zest keeps the key out of the environment of every command it runs. The key file is plain text, though: any program running as you can read it, including a command you approve.

An approved command doing harm is how Zest works. These are security bugs:

- a command, edit or MCP call that runs without your approval, outside the allowlist, `permissions.allow_mcp_tools`, accepted edits, `--isolate` and `--yes`;
- an MCP server starting under `--isolate`, or coming from anywhere but your config file and, for one session, the editor running `zest acp`;
- the `skill` tool reading a file outside the folder of an installed skill;
- the `read` tool reading, without your approval, a file outside the project or one with a secret-looking name, or reading Zest's own config and state folders at all, other than the current session's saved outputs;
- an approval prompt that shows something other than what runs, such as text hidden by escape sequences, look-alike characters or duplicate JSON keys;
- terminal control sequences from the model, a file or command output reaching your terminal unsanitized, for example OSC 52 clipboard writes;
- the API key appearing in a command's environment, a log, a session journal, the output or an error;
- Zest loading a `.env` file or any configuration from the project folder into its own settings;
- a network request other than to the model endpoint, the release check, `zest update` and the remote MCP servers in your config file or named by the editor running `zest acp` (with their sign-in servers), or a release check that sends more than the bare request;
- a crash-recovery path that runs a command a second time.

[Container isolation](reference/isolation.md) explains what `--isolate` does and doesn't contain, and [Install](guides/install.md#check-a-release-first) how to check that a release came from this repository's release workflow.

Two more things to know:

- **The allowlist is a convenience, not a security boundary.** Commands on the allowlist in your config file run without asking, with your permissions. Many common commands run code the project controls: `git status` runs programs set in the repository's `.git/config`, so an allowlisted `git` command runs with git's hooks and file-system monitor turned off, and asks first when the repository's config sets anything but a few harmless keys (see [Allowlisted git commands](reference/config.md#allowlisted-git-commands)); `find -exec` and `rg --pre` run commands, and `make`, `go test` and `npm test` run project code. With accepted edits on, the model can write files that an allowlisted command then runs. `zest config check` warns about entries like these, but its list is incomplete. [The allowlist](reference/config.md#the-allowlist-is-a-convenience-not-a-security-boundary) lists the known traps.
- **The release check and `zest update` are Zest's only requests apart from the model endpoint.** Each time the interactive UI starts, Zest asks `api.github.com` in the background whether a newer release exists, with no version, identifier or key, and never with `--print`. GitHub learns your IP address and that you run Zest. Set `updates.check = false` in the config file to turn it off; it is also off whenever `CI` or `GITHUB_ACTIONS` is set. Only `zest update` or `/update` downloads a release, and only GitHub's own assets, checked against the release's `SHA256SUMS`. See [The release check](reference/release.md).

Your config, key and sessions live in folders only your account can read; a session holds your prompts, the model's replies, every command's output (the whole of a cut one, up to 32 MiB, in its own file) and every edit, so it can hold secrets. [Where Zest keeps its files](reference/files.md) gives the paths and how long sessions are kept.
