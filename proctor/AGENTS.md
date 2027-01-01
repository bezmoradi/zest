# Proctor specifications

Proctor is Zest's only automated test. Specs are an agreement: when one fails, fix Zest, never the spec, unless the requirement itself changed. Never loosen an assertion, a timeout or a route to make a run pass.

[`main/`](main/AGENTS.md) has rules of its own. A spec that types into Zest or reads its screen also follows [screen specs](../docs/rules/screen-specs.md).

- There are three suites, and a fourth for searching. `main/` is authoritative in CI. `docker/` holds only the specs that need Docker (the isolation family), since Proctor refuses an authoritative run whose Zest container can reach a Docker socket (MODE-06); it runs non-authoritatively in a VM in CI. A scenario that only macOS can show goes in `macos/`, since an authoritative run on Linux must run every scenario of its suite, and only a run on a Mac, by the `pre-push` hook or by hand, covers it. Every other spec goes in `main/`.
- `undo/` holds only the tables that `make discover-undo` fills with generated tasks; CI never runs it. A domain in its `discovery.yaml` stays inside what its table claims. A counterexample becomes a scenario in `main/`, never a looser expectation.
- Every run uses a dummy key with key source `env`, `ANTHROPIC_BASE_URL`, `OPENAI_BASE_URL` and `GOOGLE_GEMINI_BASE_URL` pointing at the simulator, and a fresh `ZEST_HOME`. Never a real key. The policy's `defaults` give all three addresses to every command, so a new command can't reach a real API. A command that unsets one, to test Zest without it, sets `HTTPS_PROXY` to the simulator or a closed local port, so nothing it sends leaves the machine.
- Every helper process a scenario starts ends by itself within about a minute after the scenario's longest wait, since Zest runs each command in a session of its own, which Proctor's cleanup doesn't reach when a step fails or Zest is broken. A loop that waits for a file counts its rounds, as in `until [ -e release ] || [ $((n+=1)) -gt 600 ]; do sleep 0.1; done`, and a command that only has to keep running is a `sleep` of 90 seconds, or of a little more than the scenario's longest wait.
- No spec reaches this machine's keychain, git configuration, browser, clipboard or mail. The policy's `defaults` set `GIT_CONFIG_NOSYSTEM=1` for every command, since Apple's git comes with a system configuration that asks the login keychain, and every command that starts Zest or git gets a `HOME` of its own. A command that starts `zest mcp login` sets `BROWSER` to a stand-in, and one that pastes an image puts a stand-in for `osascript`, `wl-paste` and `xclip` first on `PATH`. A spec that needs the keychain itself runs on Linux only, where the test image has none.
- Environment scripts find the repository through `$PROCTOR_CHECKOUT`, not their own path.
- Proctor starts every command in a session of its own, without a controlling terminal, also when `proctor run` starts from one; a spec without `--autopilot` relies on that, since it expects no approval channel. That needs Proctor 0.15.1 or later; `requires.proctor` is `0.32`.
- A step that runs an `observe` command needs a claim that a run printing nothing would fail, such as `contains` or a non-empty `equal` on `$.stdout_text`; `$.exit_code`, `excludes` and an empty `equal` alone don't count (EXE-03, Proctor 0.21). A helper that may rightly print nothing, such as `containers`, ends with a fixed line like `listed` to assert on.
- Request bodies are kept only up to 64 KiB, so keep spec conversations short and assert with `match.anthropic` or `body_paths`. A cut entry still has its count and the fields outside its body judged, such as `$.count`; a claim inside a cut body fails as unjudgeable instead of being judged on the first 64 KiB.
- A `respond` step or a route file can break a stream (`stream: {pause, stop_after, error | drop}`) and send tool input as text. Since Proctor 0.20, a `respond` step's `anthropic` answer takes thinking, redacted thinking and compaction blocks and `usage.iterations`; use those.

```text
proctor validate -c proctor/main/proctor.yaml      check the main suite
proctor validate -c proctor/docker/proctor.yaml    check the Docker suite
proctor validate -c proctor/macos/proctor.yaml     check the Mac suite
proctor validate -c proctor/undo/proctor.yaml      check the undo tables, about a minute
make proctor                                       build and run the main suite locally
make proctor-container                             run it in containers, as CI does; needs Docker
make proctor-macos                                 run the Mac suite
make proctor-docker                                run the Docker suite; needs Docker
make discover-undo                                 search for faults in /undo, about 25 minutes
proctor diff -c proctor/main/proctor.yaml --base origin/main --working-tree  see what a change does to the specs
```
