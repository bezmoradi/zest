# Hand checks

What Proctor can't reach is checked by hand. Each check has steps and an expected result, and each run is recorded below with the commit, platform and date. Every check runs before each release. When a Proctor feature covers one, it becomes a spec and leaves this list.

A real-API check uses the maintainer's own key, run by the maintainer, never by an agent or in CI.

## Checks

### HC-01: SSE parsing across chunk boundaries

Proctor's simulator can stop or drop a stream between events but never splits one event across reads.

- Steps: stream a long reply with a tool call through a proxy that splits the response body into reads of 1 to 7 bytes.
- Expected: the same response, tool call and input as an unsplit run; no tool runs from a partial response.

### HC-02: Interactive terminal UI

- Steps: run an interactive session in a color terminal and in a monochrome one (`TERM=dumb`, `NO_COLOR=1`); approve a long diff.
- Expected: every kind of line (user text, assistant text, command, output, approval, denial, timeout, error) is distinguishable without color; the approve key can't approve text that wasn't reachable.

### HC-03: Process cleanup on WSL 2, and a project on `/mnt/c`

- Steps: run the process-cleanup and edit specs' scenarios by hand on WSL 2, then in a project under `/mnt/c`.
- Expected: no process left after cancel or timeout; locking, file modes, renames and CRLF files behave as on Linux, or Zest reports the difference.

### HC-04: Locking on a network filesystem

- Steps: open a session whose state folder is on NFS or SMB.
- Expected: Zest warns that locking may not hold.

### HC-05: A real run against the Anthropic API

- Steps (maintainer only, own key): `zest --print "list the files here"` with the default model in a scratch folder.
- Expected: one approved `bash` call, a final answer, exit code 0, and no key in the journal, logs or output.

## Results

| Check | Commit | Platform | Date | Result | By |
|---|---|---|---|---|---|
