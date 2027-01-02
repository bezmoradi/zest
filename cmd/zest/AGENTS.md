# cmd/zest

The composition root: it may import everything, and wires the concrete adapters into the core.

Read as well, when your change touches it: [shell and screens](../../docs/rules/shell-and-screens.md) for a command, [keys](../../docs/rules/keys.md) for reading a key or writing text that could hold one, [trust](../../docs/rules/trust.md) for settings and approvals, [processes](../../docs/rules/processes.md) for starting a program, [sign-ins](../../docs/rules/sign-ins.md) for a sign-in.

- It never invents a rule of ours either: [that rule for adapters](../../internal/adapters/AGENTS.md#rules) holds here too.
- It constructs each adapter and wires it in with one line in the file for its concern. It builds a session's one provider from its table of providers.
- **A library that logs by itself** writes through Go's standard logger, which `library-log.go` sends to Zest's log with the keys hidden and every quoted text left out, never to the screen; a command without a log drops it. It hides the keys Zest has already read, short ones too, and reads none itself, since Go's logger holds a lock while it writes and a slow keychain would hold up the exit. Before any key was read, the line is logged without its text.
