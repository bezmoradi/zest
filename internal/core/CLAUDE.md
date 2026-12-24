# internal/core

The core holds the agent loop, the approval policy and session integrity. It renders no terminal, speaks no vendor's protocol and imports only the standard library and other core packages.

## Aggregates

Each aggregate is `internal/core/<aggregate>/` with up to three layers:

- `domain/`: types, their invariants and pure rules. It imports nothing outside its own aggregate except other aggregates' `domain` and the hubs.
- `ports/`: the interfaces this aggregate owns and adapters implement, one per file (see `.claude/rules/ports.md`).
- `services/`: logic that uses ports, never an adapter.

Across aggregates a package may import another aggregate's `domain` and `ports`, never its `services`. `agent/services` is the only package that coordinates several aggregates. Each allowed pair is listed in `.go-arch-lint.yml`, so a new cross-aggregate import shows up as a visible change to that file.

Create a package only when its code is written. A new file belongs to its aggregate; never move code into a hub to get past the lint.

## Hubs

- `shared/`: pure vocabulary such as IDs and timestamps. It imports nothing and uses only the standard library.
- `contracts/`: infrastructure ports with no owning aggregate, such as the logger and the output sanitizer. It may reference `shared` only.

## No serialization tags

Core types carry no struct tags at all. The journal, the JSONL output and the provider's wire format are adapters' work; an adapter maps core types to its own wire types. `scripts/check-arch.sh` fails on any tag under this folder, and on an import of `encoding/json` (any version), `encoding/xml`, `encoding/gob` or `reflect`.
