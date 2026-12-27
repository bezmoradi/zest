# API keys

- **The API key** comes only from the key port. It never goes into the journal, logs, errors, diagnostics, config output or a child process's environment. Errors never include request headers. The tokens of the ChatGPT sign-in are keys under this rule, and go only to the issuer their file names and its API.
  - The one exception is a file whose name holds the key: the path lists of an `undo` record keep the name, since undoing again needs it, while the record's text, the screen and the model get it hidden.
  - The telemetry header variables (`OTEL_EXPORTER_OTLP_HEADERS` and its per-signal forms) are kept out the same way: the otel adapter lists them in `HeaderVariables`, and `cmd` passes them to `ChildEnv` with the key variables. Zest refuses to start when an `OTEL_EXPORTER_OTLP_*ENDPOINT` variable holds a user name or password, since children get those variables.
- **Which keys are hidden.** Every key Zest has read so far (`cmd/zest/keys-read.go`), one read after the adapter was built included. In the text of an API error, not a key under 16 bytes, which could be an ordinary word (`KeysInProse`).
  - Pass the keys as a function (`Secrets`, `HiddenKeys`) and call it at each use, never as a list taken once: a shell, a tool or a session can outlive the moment a key is typed in `/settings`.
  - A key the user types is added to `keysRead` before it is checked.
- **How text is hidden.** Hide before you cut: half a key is no longer found.
  - The text of an API error is untrusted: a provider adapter passes it through `Config.HideKeys` before it cuts, logs or returns it.
  - Where the text may hold terminal escapes, hide with `domain.HideAsShown`, or with the `hide` package where the text comes in pieces or is cut raw, since sanitizing joins a key that an escape split.
  - A reply that isn't kept is recorded only through `discardedRecord` (`internal/core/agent/services/journal.go`), which hides the keys too; a kept reply is saved as it came, since it is sent back.
  - A web search's query or URL goes through `HideKeysInWebCall` before any front end shows it, live or from the journal.

## The `hide` package

- It keeps back a trailing piece that could still become a key, and tells the skill source where to cut a file so that no key is halved. `cmd` hands it the keys from `tools/skill`, since the source may not import `hide`.
- It also finds a key that terminal escapes split, since the sanitizer joins it again. Which bytes of an escape the sanitizer removes comes from the sanitizer's own `NextInEscape` (`sanitizers/ansi/escape.go`), which `cmd` hands to each of them, so there is one set of rules.
- It keeps every unfinished match of one pass side by side, so its time grows with the length of the text and no text can hold Zest up.
