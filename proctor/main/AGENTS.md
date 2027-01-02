# The main suite

The rules of [every suite](../AGENTS.md) hold too.

## Drivers and environment

- A driver declares at most 200 commands, so the commands that install, update or fetch a release are in the `releases` driver, those that run Zest with telemetry on are in `telemetry`, those that run it with Google Gemini in `gemini`, those that run it with Grok or a server of the user's own in `services`, those that sign in or use a sign-in in `logins`, against `zest-login-fake`, and every other one is in `zest`. A new `cli` driver needs a binding in `up.sh` and in `ci-up.sh`, and a new helper program a line in `programs.sh`.
- Zest runs as a `cli` driver with a `container` binding in CI and on loopback locally. On loopback on macOS the simulator speaks http; in containers it speaks https with its own test CA, which Zest trusts through `SSL_CERT_FILE`.
- A service without an address variable gets its address from the scenario's config file, whose `base_url` starts with `SIMULATOR`: each command of the `services` driver puts the simulator's address there.
- The GitHub simulator serves a stand-in release v999.0.0 for `zest update` from `environments/sims/github/v999.0.0/`, made by `env/release-archives.sh`: its `zest` is a script that prints `zest v999.0.0`. To change those files, run the script on that folder again and commit what it writes, never edit them by hand.
- [What is built before a run](../../docs/development.md#what-is-built-before-a-run) is only what changed, so a change to `env/` must keep three things true: `programs.sh` builds straight onto the last program, never to another name that is renamed, or Go links everything again; `sources` in `wasm.sh` covers whatever goes into a module, or a run tests a stale one; and an environment script that starts `prepare.sh` or `up.sh` does so with `exec`, since both find the run's folder by the process ID of the Proctor above them.
- A scenario that expects an extension's view to be drawn uses `wasm:draws`, whose guest `tools/wasmguests/drawer` leaves out `encoding/json`, `fmt` and the network: a guest with those needs half of the 200 ms only to start, and fails on a busy machine.

## Specs

- All scenarios of an instance share one project folder, and every task starts with a snapshot of the folder Zest runs in, so what earlier scenarios left there makes a later one slow, or adds a notice. A scenario whose tasks run a command, an edit or the builder starts Zest in a folder of its own: `start-in-home` for tmux, `otel-print-in` for telemetry, `in:FOLDER` for `openai-home` and the `home` command of `gemini` and `services`. The invariant `shared-folders-stay-small` runs after every scenario and fails the first one on its instance that leaves more than 500 files in one folder of `project` or `hostile` or loose in either, a folder or a file that can't be read, or a file over 20 MiB. Such a scenario removes its folder in `cleanup`; Proctor doesn't name a second one behind it, so run again after a fix.
- Keep a hand-written SSE body only for what the simulator can't express, such as cache usage fields (`pricing.yaml`) or a deliberately broken or future-API stream (`streams.yaml`, `stops.yaml`); those skip the simulator's validator, so review them carefully.
- The simulator sends each stream event in one piece. To split a stream across reads, break a download, break the network or hold an answer, use [`zest-split-proxy`](tools/splitproxy/AGENTS.md).
- A run with `ZEST_SLOW_GIT=1` (on loopback only) makes every snapshot 1.5 s slower, so a scenario that counts on a fast machine fails here instead of in the pipeline. Run new and changed scenarios that way too.
- `zest-mcp-fake` stops after 4 minutes, or sooner with `--life`.
- Two undo scenarios prove their fix on one kind of disk only, and pass anywhere without it: `us-08` needs a disk that keeps letter case, so read its result from CI's Linux run; `us-09` needs one that takes two spellings for one name, so read its from the run on a Mac.
- JSONL output is checked line by line by `tools/jsonlcheck` against `schemas/jsonl-v1.strict.schema.json`, and each `usage` record's `run_cost_usd` against the sum so far, and its `run_cost_at_least` against every `cost_unknown` so far; keep that schema generated together with `docs/reference/jsonl.schema.json`.
