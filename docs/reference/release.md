# The release check

Zest tells you when a newer release exists, and `zest update` installs it. [The security model](../security.md) lists every other network request Zest makes.

## What it does

- It runs every time the interactive UI starts (`zest`, `zest "prompt"`, `--resume`, `--continue`), with no once-a-day limit and no stamp file. It never runs with `--print` or `--print --output jsonl`, never for a subcommand (`zest version`, `zest sessions`, `zest key`, `zest config`), and never when stdin or stdout isn't a terminal.
- It starts in the background when the session starts, so it never delays a run. It gives up after 3 seconds, and exiting Zest before the answer arrives cancels it.
- It sends one `GET` to `https://api.github.com/repos/bezmoradi/zest/releases/latest` with `Accept: application/vnd.github+json`, `X-GitHub-Api-Version` and `User-Agent: zest`, plus the `Accept-Encoding: gzip` that Go's HTTP client adds, and nothing else: no version, no identifier, no cookie, no key. It honours `HTTPS_PROXY`, never follows a redirect, and reads at most 1 MiB of the answer.
- It uses the answer only when it is a published release (not a draft or a prerelease) whose tag is exactly `vMAJOR.MINOR.PATCH`, so a tag can't carry terminal escape sequences or other text onto your screen. A build with `make build` reports the last release's tag and how many commits it is past it, such as `v1.1.0-66-gf35bd16`, and counts as newer than that release and older than the next. A plain `go build` reports the version Go records, such as `v1.1.1-0.20261231154610-2bff43224125`, and is compared the same way; one built without git's data reports `(devel)`, and Zest then doesn't look for a newer release.
- When the release is newer than the running Zest, the UI shows one notice line as soon as the answer arrives, below the session's startup notices or between the lines of a run that is under way:

  ```text
  ! Zest v1.2.0 is available (you have v1.1.0): type /update to install it, or run zest update. Release notes: https://github.com/bezmoradi/zest/releases/tag/v1.2.0
  ```

  `/update` and `zest update` are drawn in the command color of a built-in theme, the default one's when you use a theme file, as [every command in a message](commands.md#messages) is; with `NO_COLOR` they stand in backticks. Nothing is printed when the session ends. The check itself never downloads or installs anything; only [`zest update`](#zest-update), or `/update` in the session, does.
- A failure (no network, an error status, a redirect, an answer that isn't a release, a slow answer) is silent: Zest writes one `release check failed` line to `logs/zest.log`, with the error and nothing from the answer. The next start asks again.

GitHub learns your IP address, that you run Zest, and how often you start it.

## `zest update`

A `zest` that reports `(devel)` has no version to compare, so `zest update` refuses and names the install command. Otherwise `zest update` (or `/update` in the session) asks the same release source, with the same rules, whether a newer release exists, and if one does, installs it over the `zest` that runs. It runs no script and starts no other program.

- When the latest release isn't newer, it prints `Zest v1.1.0 is up to date (the latest release is v1.1.0).` and exits 0.
- Otherwise it finds the `zest` that runs, following symbolic links to the file itself, and first checks that it can create a file in that file's folder. When it can't, it prints the [install command](../guides/install.md) instead and exits 1, without downloading anything:

  ```text
  zest: can't write in /usr/local/bin, so `zest update` can't replace /usr/local/bin/zest (permission denied). Install Zest v1.2.0 with the install command instead:
    curl -fsSL https://github.com/bezmoradi/zest/releases/latest/download/install.sh | sh
  ```

- It downloads two of the release's own assets from `https://github.com/bezmoradi/zest/releases/download/<tag>/`: `SHA256SUMS` (at most 64 KiB) and the archive for this machine, `zest-<version>-<os>-<arch>.tar.gz` (at most 128 MiB; on a Mac with Apple silicon it takes the arm64 build even when the zest that runs is the amd64 one under Rosetta), with `Accept: application/octet-stream` and `User-Agent: zest`, through `HTTPS_PROXY` when it is set. The tag in the URL is the latest release's tag exactly as GitHub reports it; a tag that isn't `vMAJOR.MINOR.PATCH` with no leading zeros, such as `v00.3.0`, stops the update with `the latest release's tag isn't a version vMAJOR.MINOR.PATCH` before anything is downloaded. Each download may follow one redirect, GitHub's, to `https://release-assets.githubusercontent.com` or `https://objects.githubusercontent.com`; any other redirect, and a second one, stops the update. Each download gives up after 5 minutes. `zest update` says `downloading Zest v1.2.0` on stderr when it starts, and `/update` shows `downloading Zest v1.2.0 · Ctrl+C stops it`.
- It checks the archive as [the install script](../../scripts/install.sh) does: the archive's SHA-256 must be the one the release's `SHA256SUMS` lists for it; only then is it unpacked, in memory, and it must hold exactly the folder `zest-<version>-<os>-<arch>/` with plain files in it, among them a `SHA256SUMS` that lists `zest`, every file it lists with a matching SHA-256, and `zest` marked executable. Unlike the install script, it doesn't run the new `zest` to check its version. Like the install script's, this check catches a damaged download, not a replaced release: whoever can publish a release on GitHub also writes its `SHA256SUMS`. `zest update` doesn't check the release's attestation; to tie a release to the release workflow, check it with `gh attestation verify` as [Install](../guides/install.md) shows.
- It writes the new `zest` to a temporary file in the same folder, gives it the mode of the file it replaces, and renames it over that file, so the old `zest` is replaced whole or not at all. Any failure leaves the old `zest` as it was, removes the temporary file, prints what went wrong and exits 1; Ctrl+C stops it the same way, with exit code 130. In the session, Ctrl+C on an empty input with no run in progress stops `/update`, which says `update stopped; Zest wasn't changed`.
- On success it prints `Updated /Users/you/.local/bin/zest from v1.1.0 to v1.2.0; the new version runs from the next start.` and exits 0. The path is the file it replaced: the `zest` that ran, or the file it leads to when it is a link. With two copies on your `PATH`, that is the first one, and the other stays as it was. A session that is open goes on running the old version until it ends; another `/update` in it says `Zest v1.2.0 is already installed; it runs from the next start` and downloads nothing.
- It refuses, with exit code 2 and before anything is sent, whenever `CI` or `GITHUB_ACTIONS` is set to a non-empty value. `updates.check = false` doesn't stop it: you asked for it.

## Turning it off

- `updates.check = false` in the [config file](config.md) turns it off.
- It is also off whenever `CI` or `GITHUB_ACTIONS` is set to any non-empty value.

## `ZEST_RELEASES_URL`

`ZEST_RELEASES_URL` replaces the release source's URL, so Zest's own tests can point the check and `zest update` at a simulator standing in for GitHub. Leave it unset in normal use.

- It must be an absolute `https` URL with no user name, password or fragment. `http` is accepted only for `127.0.0.1`, `::1` and `localhost`, the same rule as `ANTHROPIC_BASE_URL`.
- When the check runs with it, the interactive session names it among its startup notices:

  ```text
  using the release source https://releases.example.test/repos/bezmoradi/zest/releases/latest (from ZEST_RELEASES_URL)
  ```

- A URL that breaks these rules turns the check off for that session: nothing is sent, nothing is shown, and `logs/zest.log` gets one `release check failed` line with the reason.
- The other rules still apply: the check runs only in an interactive session, and never when it's turned off.
- `zest update` with it refuses a URL that breaks these rules with exit code 2 and a message that names the rule but never the URL, so a password in it isn't shown; otherwise it prints the same `using the release source` line on stderr before it sends anything, and downloads the assets from the same scheme, host and port, at `/bezmoradi/zest/releases/download/<tag>/<name>`; a redirect may lead only to that same scheme, host and port. Whoever serves that URL chooses the `zest` that gets installed, since `SHA256SUMS` comes from there too.

A tool that sets variables for a project folder, such as direnv, can set it too, so if you see that notice and didn't set the variable, check what your shell exports, and don't run `zest update` until you know where it comes from.
