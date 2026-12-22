---
paths:
  - "proctor/**"
  - "proctor-docker/**"
  - ".github/workflows/proctor.yml"
---

# Proctor specifications

Proctor is Zest's only automated test. Specs are an agreement: when one fails, fix Zest, never the spec, unless the requirement itself changed. Never loosen an assertion, a timeout or a route to make a run pass.

- There are two suites. `proctor/` is the main one, authoritative in CI. `proctor-docker/` holds only the specs that need Docker (the isolation family), since Proctor refuses an authoritative run whose Zest container can reach a Docker socket (MODE-06); it runs non-authoritatively in a VM in CI. A spec that needs Docker goes in `proctor-docker/`; every other spec goes in `proctor/`.
- Zest runs as a `cli` driver with a `container` binding in CI and on loopback locally. On loopback on macOS the simulator speaks http; in containers it speaks https with its own test CA, which Zest trusts through `SSL_CERT_FILE`.
- Every run uses a dummy key with key source `env`, `ANTHROPIC_BASE_URL` and `OPENAI_BASE_URL` pointing at the simulator, and a fresh `ZEST_HOME`. Never a real key. The policy's `defaults` give both addresses to every command, so a new command can't reach a real API. A command that unsets one, to test Zest without it, sets `HTTPS_PROXY` to the simulator or a closed local port, so nothing it sends leaves the machine.
- No spec reaches this machine's keychain, git configuration, browser, clipboard or mail. The policy's `defaults` set `GIT_CONFIG_NOSYSTEM=1` for every command, since Apple's git comes with a system configuration that asks the login keychain, and every command that starts Zest or git gets a `HOME` of its own. A command that starts `zest mcp login` sets `BROWSER` to a stand-in, and one that pastes an image puts a stand-in for `osascript`, `wl-paste` and `xclip` first on `PATH`. A spec that needs the keychain itself runs on Linux only, where the test image has none.
- Environment scripts find the repository through `$PROCTOR_CHECKOUT`, not their own path.
- Interactive specs drive Zest through `script(1)`, which the test image provides. A spec that checks the screen itself, such as the cursor's position, the `/` list or a resize, runs Zest inside tmux through `env/zest-tmux.sh` (the `tmux-server`, `tmux` and `tmux-screen` commands), which prints the cursor, its row, whether it shows and the screen as tmux shows them; its `hex` operation sends raw bytes, such as a terminal's focus report. A spec that checks colors starts Zest with `start-truecolor` and reads the screen with its colors through `tmux-colors`, and a spec that checks the scrollback reads it through `tmux-history`; never check typed text in `script(1)`'s raw output, since the renderer can draw it across two frames. The tmux session is named after `${run.id}`, so every read is this run's.
- A `respond` step or a route file can break a stream (`stream: {pause, stop_after, error | drop}`) and send tool input as text. Since Proctor 0.20, a `respond` step's `anthropic` answer takes thinking, redacted thinking and compaction blocks and `usage.iterations`; use those. Keep a hand-written SSE body only for what the simulator can't express, such as cache usage fields (`pricing.yaml`) or a deliberately broken or future-API stream (`streams.yaml`, `stops.yaml`); those skip the simulator's validator, so review them carefully.
- `/model`, `/effort` and `/theme` save to the config file. A tmux spec that uses them starts Zest with `start-home` and a folder of its own, or later scenarios in the same instance inherit the change.
- The simulator sends each stream event in one piece. To check Zest reading a stream split across reads, run it through `proctor/tools/splitproxy` (the `split-print-auto` command), which hands every response body to Zest in writes of 1 to 7 bytes and writes their count to a summary file the spec reads. `zest-split-proxy --archive cut|stall -- PROGRAM ARGS` (the `update-broken` command) stands before the release source instead and breaks or holds an archive's download halfway, which the simulator can't.
- JSONL output is checked line by line by `proctor/tools/jsonlcheck` against `proctor/schemas/jsonl-v1.strict.schema.json`, and each `usage` record's `run_cost_usd` against the sum so far; keep that schema generated together with `docs/reference/jsonl.schema.json`.
- Proctor starts every command in a session of its own, without a controlling terminal, also when `proctor run` starts from one; a spec without `--autopilot` relies on that, since it expects no approval channel. That needs Proctor 0.15.1 or later; `requires.proctor` is `0.24`. Proctor's terminal mode (`terminal: true` commands with `cli.screen`, since 0.17) could replace `script(1)` and tmux; the specs don't use it yet, and its screen keeps no colors, so color checks need tmux.
- The GitHub simulator serves a stand-in release v999.0.0 for `zest update` from `proctor/environments/sims/github/v999.0.0/`, made by `proctor/env/release-archives.sh`: its `zest` is a script that prints `zest v999.0.0`. To change those files, run the script on that folder again and commit what it writes, never edit them by hand.
- A step that runs an `observe` command needs a claim that a run printing nothing would fail, such as `contains` or a non-empty `equal` on `$.stdout_text`; `$.exit_code`, `excludes` and an empty `equal` alone don't count (EXE-03, Proctor 0.21). A helper that may rightly print nothing, such as `containers`, ends with a fixed line like `listed` to assert on.
- Request bodies are kept only up to 64 KiB, so keep spec conversations short and assert with `match.anthropic` or `body_paths`. A cut entry still has its count and the fields outside its body judged, such as `$.count`; a claim inside a cut body fails as unjudgeable instead of being judged on the first 64 KiB.

```text
proctor validate                                   check the main suite
proctor validate -c proctor-docker/proctor.yaml    check the Docker suite
make proctor                                       build and run locally
proctor diff --base origin/main --working-tree     see what a change does to the specs
```
