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

### HC-06: A key file another user owns

Proctor runs as one user and can't give a file to another.

- Steps: `sudo install -o nobody -m 0600 /dev/null "$ZEST_HOME/api-key"` with a dummy key in it, then `zest key status` and `zest --print "hi"` against the simulator.
- Expected: both exit 2 with a message that the key file belongs to another user ID; no request is sent, and the variable isn't used instead.

### HC-07: The terminal after Ctrl+C at the key prompt

Proctor reads what `script(1)` shows, but the pseudo-terminal is gone once `zest key set` exits, so it can't check the terminal's settings afterwards.

- Steps: in a real terminal, run `zest key set`, type a few characters, press Ctrl+C; then type at the shell prompt.
- Expected: exit status 130, "nothing was stored", no key file, none of the typed characters shown, and the shell echoes what you type again.

### HC-08: Installing a release

- Steps (after the first release is published): on macOS, Linux and WSL 2, run the release's `curl -fsSL https://github.com/bezmoradi/zest/releases/download/vX.Y.Z/install.sh | sh` as an ordinary user; then run the `gh attestation verify` command from the release notes on the downloaded archive; then change one byte of a downloaded archive and run the rendered `install.sh` against it from a local web server.
- Expected: `zest` is installed into `~/.local/bin` without sudo and `zest version` prints the release's version; the attestation check passes for `--signer-workflow bezmoradi/zest/.github/workflows/release.yml`; the changed archive is refused and nothing in `~/.local/bin` changes.

### HC-09: The release check against GitHub

- Steps: with a published release newer than the build, and no `ZEST_RELEASES_URL`, open `zest` in a terminal with a fresh `ZEST_HOME`, quit, and open it again; repeat with `CI=1`.
- Expected: the first session prints the one-line notice when it ends and writes `release-check`; the second prints nothing; with `CI=1` nothing is asked. Proctor's spec 22 points the check at a simulator over http, so the default URL and TLS to GitHub are covered only here.

### HC-10: Approval prompts in `--print` with a terminal

Proctor runs `--print` without a controlling terminal, so the line prompter is never reached.

- Steps: in a scratch folder with the simulator from `make proctor`, run `zest --print` from a terminal with a reply that asks for an inside edit, an outside edit (`../x.txt`), and `curl -s http://127.0.0.1:9 > /tmp/x`.
- Expected: the inside edit shows its absolute path, `inside the project` and the unified diff; the outside edit shows `outside the project` with `old text:` and `new text:`; the command shows `note:    uses the network · writes outside the project`. Each asks `[y]es once / [n]o`; the line prompter offers neither always allow nor accept edits.

### HC-11: Always allow with an unusual config file

- Steps: in the UI, answer `a`, then `y`, at a simple command's prompt three times: with `config.toml` a symbolic link to a file elsewhere; with the config folder made read-only (`chmod 0500`); and with `config.toml` holding `[permissions]` as an inline table (`permissions = { allow = [] }`).
- Expected: the link stays a link and its target gets the entry with its mode kept; the read-only folder gives `! couldn't add to the allowlist: …; running it once` and the command runs once; the inline table gives the same notice naming the inline table, and the file is unchanged.

### HC-12: Recovering an edit that was being written (EDT-07)

Proctor can't stop Zest between `edit_writing` and `tool_completed`, so this uses a journal cut by hand.

- Steps: with the simulator from `make proctor`, run `zest --print --yes` in a scratch folder with a reply that edits `a.txt` (one replacement), then a text reply. In the session's journal, delete the `tool_completed` record of that edit and every line after it. Resume it three times with `zest --print --resume <id> "go on"`, after setting `a.txt` first to its edited text, then to its original text, then to something else; restore the cut journal before each resume. Repeat once with an edit that creates a new file, removing the file before the resume.
- Expected: the recovered results are *completed* ("Applied: ..."), *not run (interrupted)* ("... so the file is unchanged.") and *outcome unknown*, and the new file's case is *not run (interrupted)*. `a.txt` is never written by the resume. After the *outcome unknown* case, the same edit asked for again under `--yes` and without a terminal is denied as `no-approval-channel`.

### HC-13: An edit through a symbolic link to a protected folder

- Steps: in a scratch git repository, `ln -s .git dotgit`; run `zest --print --accept-edits --output jsonl` with a reply that creates `dotgit/hooks/post-checkout`.
- Expected: the `action_requested` record has `location: "protected"`, the edit is denied as `no-approval-channel`, Zest exits 3 and no hook is written.

## Results

| Check | Commit | Platform | Date | Result | By |
|---|---|---|---|---|---|
