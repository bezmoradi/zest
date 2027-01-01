# Installation

```sh
curl -fsSL https://github.com/bezmoradi/zest/releases/latest/download/install.sh | sh
```

The script:

- runs on Linux and macOS, amd64 and arm64, and stops with one line on anything else. On Windows, run it inside WSL 2: there is no native Windows build;
- needs `curl`, `tar`, and `sha256sum` or `shasum`, and stops with one line when one is missing;
- downloads the release's archive for your platform (the arm64 one on a Mac with Apple silicon, also from a terminal that runs under Rosetta), checks it against the SHA-256 written into the script and against the archive's own `SHA256SUMS`, and checks that its `zest version` prints the release's version;
- installs `zest` into `~/.local/bin` without sudo;
- changes nothing in the install folder when a download or check fails.

Zest runs the model's commands with `bash`. The script prints a note when `bash` isn't on your `PATH`; install it before you use Zest.

When `~/.local/bin` isn't on your `PATH`, as on a new Mac, the script prints an `export PATH=...` line. Add that line to the end of your shell's profile: `~/.zshrc` for zsh, the default on macOS, or `~/.bashrc` for bash, the default on most Linux systems. Then open a new terminal, or run the line in this one, and check that Zest runs:

```sh
zest version
```

`latest` is the newest published release that isn't a prerelease; `releases/download/v<version>/install.sh` installs that version, such as `releases/download/v0.2.0/install.sh`.

## Complete commands with Tab

To let Tab complete Zest's commands and options, add a line to your shell's profile, below the `export PATH=...` line, and open a new terminal. For zsh, in `~/.zshrc`:

```sh
autoload -U compinit && compinit
source <(zest completion zsh)
```

Leave out the first line when your profile already has it. [`zest completion`](../reference/commands.md#zest-completion) has the line for bash, fish and PowerShell, and what Tab offers.

## Install somewhere else

Set `ZEST_INSTALL_DIR` to the folder to install into:

```sh
curl -fsSL https://github.com/bezmoradi/zest/releases/latest/download/install.sh | ZEST_INSTALL_DIR="$HOME/bin" sh
```

A relative `ZEST_INSTALL_DIR` is taken from the folder you run the script in. Without `HOME`, the script needs `ZEST_INSTALL_DIR`. It stops, changing nothing, when `zest` in that folder is a folder or a link to one. When it is a link to a file, the script replaces that file and keeps the link, as `zest update` does. The script downloads from `https://github.com/bezmoradi/zest/releases/download/v<version>/`; it has no setting to download from anywhere else. It unpacks and runs the download in a temporary folder under `TMPDIR` (or `/tmp`); if that folder doesn't allow running programs, set `TMPDIR` to one that does.

## Check a release first

The script's checksums catch a damaged download, not a replaced release. Each release's archives, `install.sh` and `SHA256SUMS` carry a GitHub artifact attestation made by the repository's release workflow. To check an archive, with a signed-in [GitHub CLI](https://cli.github.com), for example version 0.2.0 on linux/amd64:

```sh
curl -fsSLO https://github.com/bezmoradi/zest/releases/download/v0.2.0/zest-0.2.0-linux-amd64.tar.gz
gh attestation verify zest-0.2.0-linux-amd64.tar.gz -R bezmoradi/zest \
  --signer-workflow bezmoradi/zest/.github/workflows/release.yml --source-ref refs/tags/v0.2.0
```

The install script prints the same command for the archive it installed, and each release's notes show it too. The archive names are `zest-<version>-<os>-<arch>.tar.gz` with `<os>` `linux` or `darwin` and `<arch>` `amd64` or `arm64`.

## Build from source

You need Git and Go 1.27.5 or later. An older Go 1.21 or later also works when `go env GOTOOLCHAIN` is `auto` (the default): Go then downloads 1.27.5 on the first build.

```sh
git clone https://github.com/bezmoradi/zest.git
cd zest
git checkout v0.2.0
make build
./zest version
```

Use the newest tag that `git tag` lists. `make build` writes `./zest`; copy it to a folder on your `PATH`, such as `~/.local/bin`. Without `make`, run `go build -tags grpcnotrace -o zest ./cmd/zest`. `make build` stamps the version from the newest tag; a plain `go build` reports the one Go records for the commit. [Development](../development.md) covers checking a change and running the specifications.

## Store the API key

Zest needs an API key for its provider: Anthropic's by default, OpenAI's with `provider.name = "openai"` ([OpenAI](../reference/openai.md)), Google's with `provider.name = "gemini"` ([Google Gemini](../reference/gemini.md)), or xAI's with `provider.name = "grok"` ([Grok](../reference/grok.md)). [Another server](../reference/other-servers.md), such as Ollama on your own computer, needs one only if it asks for it. The first time you run `zest` with no key, its [welcome screen](../reference/commands.md#the-welcome-screen) asks for the provider, its key and the default model. With OpenAI you can sign in to [your ChatGPT plan](../reference/openai.md#your-chatgpt-plan) with your browser instead. `/settings` in a session changes these later. To store only the key:

```sh
zest key set
```

`zest key set` reads the key from the terminal without echo, never from an argument or standard input, so it stays out of your shell history. It writes the provider's key file in Zest's config folder with mode 0600: `api-key` for Anthropic, `openai-api-key` for OpenAI, `gemini-api-key` for Google Gemini and `grok-api-key` for Grok. Or set the provider's variable instead:

```sh
export ANTHROPIC_API_KEY=<your-key>
```

For OpenAI the variable is `OPENAI_API_KEY`, for Google Gemini `GEMINI_API_KEY` and for Grok `XAI_API_KEY`.

When both exist, Zest uses the key file. Check which one it uses; it never prints the key:

```sh
zest key status
```

The key file is plain text: any program running as you can read it, including a command you approve. A key in a variable can be read from Zest's own process the same way. [The API key](../reference/keys.md) covers choosing one source with `key_source`, the checks Zest makes on the file, and `zest key rm`.

## First run

Start Zest in a project folder:

```sh
cd ~/projects/my-app && zest
```

With no API key yet, Zest first opens the welcome screen, then the session. At the top of the session, Zest shows these notices, each only when it applies:

- once per state folder, a notice that Zest isn't a sandbox (see [The security model](../security.md)); `zest --print` writes it on stderr instead;
- once per state folder, when the key comes from the provider's variable, such as `ANTHROPIC_API_KEY`, rather than the key file, that it uses the variable, and that `zest key set` stores the key in the key file;
- once per state folder, with [your ChatGPT plan](../reference/openai.md#your-chatgpt-plan), that Zest uses the plan, and where to see its usage;
- when `base_url` in the config file or a variable such as `ANTHROPIC_BASE_URL` sends requests to an endpoint other than the provider's own, that endpoint, on every start;
- when a spending limit is set with your ChatGPT plan, that it can't stop a run, since the plan reports no cost, on every start.

When a newer release exists, the [release check](#update)'s line follows as soon as GitHub answers. [Getting started](getting-started.md) goes on from here.

## Update

Run `zest update`, or type `/update` in the session. It downloads the newest release for your machine from GitHub, checks it against the release's `SHA256SUMS` as the install script does, which catches a damaged download but not a replaced release, and replaces the `zest` you ran in place; the new version runs from the next start. When Zest can't write in the folder that holds it, it prints the install command to run instead; running the install command again always works too. [`zest update`](../reference/release.md#zest-update) has the details.

Each time the interactive UI starts, Zest checks in the background whether a newer release exists, and when one does, shows one line inside the UI as soon as the answer arrives:

```text
! Zest v1.2.0 is available (you have v1.1.0): type /update to install it, or run zest update. Release notes: https://github.com/bezmoradi/zest/releases/tag/v1.2.0
```

The check sends one request to `https://api.github.com/repos/bezmoradi/zest/releases/latest` with no version, identifier or key, never delays a run, gives up silently after 3 seconds, and never downloads or installs anything itself. It doesn't run with `--print`, for `zest version`, `zest sessions` or the other subcommands, or when standard input or output isn't a terminal. GitHub learns your IP address and that you run Zest.

To turn it off, add this to the config file (`zest config path` prints where it is):

```toml
schema_version = 1

[updates]
check = false
```

It is also off whenever `CI` or `GITHUB_ACTIONS` is set to a non-empty value. [The release check](../reference/release.md) has the details.

## Uninstall

Do these first, while `zest` is still there:

- With `key_source = "keychain"`, the key is in the system keychain, not in Zest's folders: `zest key rm` deletes the entry, named `zest`, of the current provider. If you stored keys for several providers, set `provider.name` to each of them in turn and run it again.
- With a [ChatGPT sign-in](../reference/openai.md#your-chatgpt-plan), run `zest key logout` with `provider.name = "openai"`: it ends the sign-in at OpenAI too, which deleting Zest's folders doesn't.
- A [background command](../reference/background-shells.md) of a session that crashed can still run. Start `zest` in the project's folder: it names such commands and asks whether to stop them; press `Y`.

Then print Zest's folders and delete the binary from the folder you installed it in, `~/.local/bin` unless you set `ZEST_INSTALL_DIR`:

```sh
zest config path
rm ~/.local/bin/zest
```

The config folder holds your config file and key file; the state folder holds your sessions and logs. To delete them too, remove the folders `zest config path` printed. On macOS both are one folder:

```sh
rm -r ~/.zest
```

On Linux, without `XDG_CONFIG_HOME`, `XDG_STATE_HOME` or `ZEST_HOME` set:

```sh
rm -r ~/.config/zest ~/.local/state/zest
```

Remove the `export PATH=...` line from your shell's profile if you added one only for Zest, and the `zest completion` line. Skills in `~/.agents/skills/` and your `~/.agents/AGENTS.md` belong to every agent that reads them, so Zest's uninstall leaves them.
