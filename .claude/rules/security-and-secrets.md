---
paths:
  - "internal/**/*.go"
  - "cmd/**/*.go"
  - "configs/**/*.go"
---

# Security and secrets

- **The API key** comes only from the key port. It never goes into the journal, logs, errors, diagnostics, config output or a child process's environment. Neither do the telemetry header variables (`OTEL_EXPORTER_OTLP_HEADERS` and its per-signal forms): `ChildEnv` drops them. Errors never include request headers.
- **Project content is untrusted.** Zest reads no `.env` file and no project config. The endpoint comes only from the user config or the `ANTHROPIC_BASE_URL` process variable. Nothing in the project can add allowlist entries, change approvals or switch on autopilot.
- **Every rule that lets an action run without asking lives in the core approval policy** (`internal/core/permission/services`): the allowlist, autopilot and what it still asks for, and carrying out *always allow*. A front end only asks and passes the answer back. The one exception is `--isolate`'s approver in `internal/adapters/shells/container`, since only that adapter knows a command runs sealed off. Keeping them in one place means a new front end can't skip a prompt by accident. The deny list (`permissions.deny`) is `services.DenyGate`, which `cmd/zest` wraps around every other approver, `--isolate`'s included, so nothing can let a denied command run.
- **The approved action is the action that runs.** Tool input is decoded strictly (`encoding/json/v2`, unknown fields, duplicate keys and invalid UTF-8 rejected, fields decoded into pointers so `null` and missing fail). `Prepare` produces exactly what the user approves, with no side effects; `Execute` does only that.
- **Nothing runs from an incomplete response.** A tool call is dispatched only from a complete response whose stop reason is tool use, with the block closed, the input valid, the tool registered and the call approved.
- **Every untrusted string shown in a terminal** (model text, commands, paths, diffs, command output, errors) goes through the sanitizer first. Escape sequences are removed; control, bidirectional and zero-width characters are shown as visible escapes, not deleted. Only prose, the model's answers and the user's prompt, shows ZWJ, ZWNJ, U+FE0E and U+FE0F as themselves (`Prose`); what the user approves goes through `Reveal`, which also escapes look-alike characters.
- **Child processes** get the user's environment minus the provider key variable, `ZEST_*`, `BASH_ENV` and `ENV`, with stdin `/dev/null` (a hook's stdin holds its JSON input) and no controlling terminal. Every command run for Claude (a `bash` call, a command tool, a hook) also gets `GIT_TERMINAL_PROMPT=0`, `GIT_EDITOR=false`, `GIT_SEQUENCE_EDITOR=false`, `AGENT=zest` and `ZEST=1`, replacing any value the user had, on purpose: `AGENT` and `ZEST` let scripts tell an agent runs them. They come from one list, `CommandVariables` in `internal/core/execution/domain`, which the local runs and the `--isolate` container's `--env` arguments both use. A `git` command the allowlist runs also gets the hardened git settings (`execution/domain.HardenGit`).
- **Runs under test** use a dummy key, a simulator for the endpoint and their own `ZEST_HOME`. Never a real key, never `~/.claude`.
