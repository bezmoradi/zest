# internal/core

The core holds the agent loop, the approval policy and session integrity. It renders no terminal, speaks no vendor's protocol and imports only the standard library and other core packages: `allow.depOnAnyVendor: false` in `.go-arch-lint.yml` makes any third-party import here fail.

Read as well, when your change touches it: [keys](../../docs/rules/keys.md) for text that is saved, logged or shown (`agent/services`), [trust](../../docs/rules/trust.md) for approvals (`permission`), [processes](../../docs/rules/processes.md) for a command's environment (`execution`), [gates](../../docs/rules/gates.md#imports) when `scripts/check-arch.sh` fails.

## Aggregates

Each aggregate is `internal/core/<aggregate>/` with up to three layers:

- `domain/`: types, their invariants and pure rules. It imports nothing outside its own aggregate except other aggregates' `domain` and the hub, and never `ports` or `services`.
- `ports/`: the interfaces this aggregate owns and adapters implement. It may import `domain`.
- `services/`: logic that uses `ports` and `domain`, never an adapter.

Across aggregates a package may import another aggregate's `domain` and `ports`, never its `services`. `agent/services` is the only package that coordinates several aggregates. Each allowed pair is listed in `.go-arch-lint.yml`, so a new cross-aggregate import shows up as a visible change to that file.

Create a package only when its code is written. A new file belongs to its aggregate; never move code into the hub to get past the lint.

## The hub

`contracts/` holds infrastructure ports with no owning aggregate, such as the logger and the output sanitizer. It uses only the standard library.

## Ports

- **A port promises only what every implementation can keep.** The provider port must fit other AI labs' APIs too, so it offers one streaming call that returns a complete response or nothing, plain message blocks, and opaque provider data the core stores and returns unchanged but never reads.
- **One port per file**, named `<name>.interface.go` in kebab case: `provider.interface.go`, `tool-registry.interface.go`.
- **Plain names**: `Provider`, `ShellRunner`, not `ProviderInterface` or `IProvider`.
- **No fixed list of implementations.** The core never has an enum or switch over vendor names. A session has one provider, which `cmd/zest` hands over as the `Provider` port. Of the effort the core knows only the level's name and the message it starts from, since the conversation keeps both.

## Nothing runs from an incomplete response

A tool call is dispatched only from a complete response whose stop reason is tool use, with the block closed, the input valid, the tool registered and the call approved.

## No serialization tags

Core types carry no struct tags at all. The journal, the JSONL output and the provider's wire format are adapters' work; an adapter maps core types to its own wire types. `scripts/check-arch.sh` fails on any tag under this folder, and on an import of `encoding/json` (any version), `encoding/xml`, `encoding/gob` or `reflect`.
