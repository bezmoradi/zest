# The release check

Zest tells you when a newer release exists, the way [gopamin](https://github.com/bezmoradi/gopamin) does (OBS-02). Apart from the model endpoint, it is Zest's only network request.

## What it does

- It runs every time the interactive UI starts (`zest`, `zest "prompt"`, `--resume`, `--continue`), with no once-a-day limit and no stamp file. It never runs with `--print` or `--print --output jsonl`, never for a subcommand (`zest version`, `zest sessions`, `zest key`, `zest config`), and never when stdin or stdout isn't a terminal.
- It starts in the background when the session starts, so it never delays a run. It gives up after 3 seconds, and quitting Zest before the answer arrives cancels it.
- It sends one `GET` to `https://api.github.com/repos/bezmoradi/zest/releases/latest` with `Accept: application/vnd.github+json`, `X-GitHub-Api-Version` and `User-Agent: zest`, and nothing else: no version, no identifier, no cookie, no key. It honours `HTTPS_PROXY`, never follows a redirect, and reads at most 1 MiB of the answer.
- It uses the answer only when it is a published release (not a draft or a prerelease) whose tag is exactly `vMAJOR.MINOR.PATCH`, so a tag can't carry terminal escape sequences or other text onto your screen. A development build (`v0.0.0-dev`) is older than any release.
- When the release is newer than the running Zest, the UI shows one notice line as soon as the answer arrives, below the session's startup notices or between the lines of a run that is under way:

  ```text
  ! Zest v1.2.0 is available (you have v1.1.0): https://github.com/bezmoradi/zest/releases/tag/v1.2.0
  ```

  Nothing is printed when the session ends. It never downloads or installs anything.
- A failure (no network, an error status, a redirect, an answer that isn't a release, a slow answer) is silent: Zest writes one `release check failed` line to `logs/zest.log`, with the error and nothing from the answer. The next start asks again.

GitHub learns your IP address, that you run Zest, and how often you start it.

## Turning it off

- `updates.check = false` in the [config file](config.md) turns it off.
- It is also off whenever `CI` or `GITHUB_ACTIONS` is set to any non-empty value, as in gopamin.
- A `release-check` file in the state folder, which development builds before this change wrote, is ignored; you can delete it.

## `ZEST_RELEASES_URL`

`ZEST_RELEASES_URL` replaces the release source's URL, so the Proctor specs can point the check at a simulator standing in for GitHub (`proctor/environments/sims/github.yaml`, specs `proctor/specs/release.yaml` and `proctor/specs/cli-hardening.yaml`). Leave it unset in normal use.

- It must be an absolute `https` URL with no user name, password or fragment. `http` is accepted only for `127.0.0.1`, `::1` and `localhost`, the same rule as `ANTHROPIC_BASE_URL`.
- When the check runs with it, the interactive session names it among its startup notices:

  ```text
  using the release source https://releases.example.test/repos/bezmoradi/zest/releases/latest (from ZEST_RELEASES_URL)
  ```

- A URL that breaks these rules turns the check off for that session: nothing is sent, nothing is shown, and `logs/zest.log` gets one `release check failed` line with the reason.
- The other rules still apply: the check runs only in an interactive session, and never when it's turned off.

A tool that sets variables for a project folder, such as direnv, can set it too, so if you see that notice and didn't set the variable, check what your shell exports.
