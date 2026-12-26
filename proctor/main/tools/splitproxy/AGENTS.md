# zest-split-proxy

What the simulator can't do to an answer, this program does. A spec uses it through a command in [`proctor.yaml`](../../proctor.yaml).

- **Split a stream:** the `split-print-auto` command hands every response body to Zest in writes of 1 to 7 bytes and writes their count to a summary file the spec reads.
- **Break a download:** `--archive cut|stall -- PROGRAM ARGS` (the `update-broken` command) stands before the release source instead and breaks or holds an archive's download halfway.
- **Break the network:** `--stand-in KIND -- PROGRAM ARGS` (the `broken-network` command) is a proxy that refuses, fails, says nothing (`http-silent`, `socks-silent`, and `http-silent-aside`, which leaves the API reachable) or isn't one, one that fails only the first tunnel and opens the next to a server that says nothing (`http-fails-once`), a proxy that drops a request on a tunnel another request opened (`http-crossed-tunnels`), or an API that sends the key back after its answer. A silent proxy can hold a run for 90 seconds, so the command may take 170; give every other step that uses it `timeout: 60s`.
- **Hold an answer:** `--hold-until FILE -- PROGRAM ARGS` (the `home-first-held` mode of `path-jsonl`) holds each answer of the API until the scenario's stand-in has made FILE, at most 45 seconds, so a run can't end before the stand-in got to work; use it instead of a `delay` that hopes to be long enough.
