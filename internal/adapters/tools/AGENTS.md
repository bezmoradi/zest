# internal/adapters/tools

The rules of [all adapters](../AGENTS.md) hold too. Read [keys](../../../docs/rules/keys.md) before you cut or return output, and [processes](../../../docs/rules/processes.md) for `bash/` and `mcp/`.

- Tools register through the registry in this folder, which rejects a nil value, an empty name and a duplicate name.
- **The approved action is the action that runs.** Tool input is decoded strictly (`encoding/json/v2`, unknown fields, duplicate keys and invalid UTF-8 rejected, fields decoded into pointers so `null` and missing fail). `Prepare` produces exactly what the user approves, with no side effects; `Execute` does only that.
