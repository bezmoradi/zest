# Security policy

## Reporting a vulnerability

Report a vulnerability privately, never in a public issue, pull request or discussion:

> **[OWNER: TO BE FILLED IN.]** Name the private channel here, for example GitHub's private vulnerability reporting for this repository (turned on under Settings → Code security) or a security contact address, and how soon a reporter can expect an answer.

Include the Zest version (`zest version`), your platform, the steps that show the problem, and what an attacker gains. Leave out your API key and any other secret: a report never needs one.

Fixes ship as a new patch release of the latest version. A pushed release tag is never moved, so a fixed release always has a new version number.

## What counts as a vulnerability

Zest runs the model's commands with your operating-system account's permissions once you approve them. An approved command doing harm is how Zest works, not a vulnerability. These are vulnerabilities:

- a command or edit that runs without your approval, outside `--yes`;
- an approval prompt that shows something other than what runs, such as text hidden by escape sequences, look-alike characters or duplicate JSON keys;
- terminal control sequences from the model, a file or command output reaching your terminal unsanitized (for example OSC 52 clipboard writes);
- the API key appearing in a child process's environment, a log, a session journal, the output, or an error;
- Zest reading a `.env` file or any configuration from the project folder;
- a network request other than to the model endpoint and the release check, or a release check that sends more than the bare request;
- a crash-recovery path that runs a command a second time.

## The security model in short

- **Zest is not a sandbox.** The first run says: *Zest runs commands and edits files with the permissions of your operating-system account. Your project folder is only where commands start; it is not a sandbox. Commands can read other files, use the network, and reach anything your account can, and a command can leave a process running after Zest stops it. Review each command before you approve it.* `--yes` skips that review, so never run `zest --yes` on input you don't control, such as issue or pull request text in CI: it is the same as running that text as a script, with your key readable.
- **Project content is untrusted.** Source files, READMEs, `AGENTS.md` and command output go to the model and can carry instructions meant to trick it. They can't change Zest's permissions; you still approve each command.
- **The API key.** Zest removes the key's variable from every command's environment, but other programs running as you can still read Zest's own environment and memory. When the key comes from a key file, that file is plain text: any program running as you can read it, including a command you approve.
- **Container isolation** (`--isolate`) keeps commands off the network and away from your home folder: it refuses to start in a folder that is or holds your home folder, Zest's config or state folder or the `--config` file. Commands can still change any file in the project, including build scripts such as `Makefile` or `package.json` that later run on your machine when you run them, so review the changes before running project scripts outside the container. `git diff` in the repository you started in can be used for that, since its `.git`, hooks folder and included config files are read-only; when a command creates a `.git`, Zest moves it aside and ends the run. Inspect any repository a command made with `ls` and `cat`, never with git, whose settings can run programs (turning off `core.fsmonitor` and `core.hooksPath` doesn't stop `core.pager`, `diff.external`, textconv or filter drivers). Container escapes are a risk of the container runtime. See [docs/reference/isolation.md](docs/reference/isolation.md).
- **The release check** asks GitHub's releases API for the latest Zest release at most once a day, only in an interactive session, and only prints a one-line notice when a newer version exists. It sends nothing but the request, never downloads or installs anything, and is off when `CI` or `GITHUB_ACTIONS` is set. GitHub learns your IP address and that you run Zest. See [docs/reference/release.md](docs/reference/release.md).

## Verifying a release

Each release's archives, `install.sh`, notices and `SHA256SUMS` carry a GitHub artifact attestation made by this repository's release workflow. The install script checks only checksums, which catches a damaged download but not a replaced release. To tie a download to this repository's workflow, check it with a signed-in `gh`:

```sh
gh attestation verify zest-<version>-<os>-<arch>.tar.gz -R bezmoradi/zest \
  --signer-workflow bezmoradi/zest/.github/workflows/release.yml --source-ref refs/tags/v<version>
```
