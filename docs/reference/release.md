# The release check

Zest tells you when a newer release exists, the way [gopamin](https://github.com/bezmoradi/gopamin) does (OBS-02). Apart from the model endpoint, it is Zest's only network request.

## What it does

- It runs only in an interactive session (`zest`, `zest "prompt"`, `--resume`, `--continue`), never with `--print` or `--print --output jsonl`, never for `zest version` or `zest sessions`, and never when stdin or stdout isn't a terminal.
- It asks at most once a day. Before asking, Zest writes the time to `release-check` in its state folder (mode 0600, the Unix time in seconds), so a check that fails, times out or is cut short still counts as the day's check. A stamp less than 24 hours old stops the check; a missing, unreadable or future-dated stamp lets it run.
- It starts in the background when the session starts, so it never delays a run. It gives up after 3 seconds.
- It sends one `GET` to `https://api.github.com/repos/bezmoradi/zest/releases/latest` with `Accept: application/vnd.github+json`, `X-GitHub-Api-Version` and `User-Agent: zest`, and nothing else: no version, no identifier, no cookie, no key. It honours `HTTPS_PROXY`, never follows a redirect, and reads at most 1 MiB of the answer.
- It uses the answer only when it is a published release (not a draft or a prerelease) whose tag is exactly `vMAJOR.MINOR.PATCH`, so a tag can't carry terminal escape sequences or other text onto your screen. A development build (`v0.0.0-dev`) is older than any release.
- When the release is newer than the running Zest, Zest prints one line on stderr when the session ends normally:

  ```text
  zest: Zest v1.2.0 is available (you have v1.1.0): https://github.com/bezmoradi/zest/releases/tag/v1.2.0
  ```

  It never downloads or installs anything. A session that ends normally within 3 seconds of starting waits for the check, at most until those 3 seconds are up; a session that ends with an error prints nothing and doesn't wait.
- A failure (no network, an error status, a redirect, an answer that isn't a release, a slow answer) is silent: Zest writes one `release check failed` line to `logs/zest.log`, with the error and nothing from the answer.

GitHub learns your IP address and that you run Zest.

## Turning it off

- `updates.check = false` in `config.toml` turns it off, once the config file supports that key (M5). Until then the switch is a parameter of the wiring in `cmd/zest/release.go`.
- It is also off whenever `CI` or `GITHUB_ACTIONS` is set to any non-empty value, as in gopamin.

## For tests

`ZEST_RELEASES_URL` replaces the release source's URL (http or https), so the Proctor specs can point the check at a simulator standing in for GitHub (`proctor/environments/sims/github.yaml`, spec `proctor/specs/release.yaml`). Leave it unset in normal use.
