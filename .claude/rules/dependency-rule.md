---
paths:
  - "internal/**/*.go"
  - "cmd/**/*.go"
  - ".go-arch-lint.yml"
---

# The dependency rule

Dependencies point inward: `cmd → adapters → services → ports ← domain`.

- The core (`internal/core/**`) imports only the standard library and other core packages. `allow.depOnAnyVendor: false` in `.go-arch-lint.yml` makes any third-party import in the core fail.
- Within an aggregate, `services` may import `ports` and `domain`, and `ports` may import `domain`. `domain` never imports `ports` or `services`.
- Across aggregates, only another aggregate's `domain` and `ports`, never its `services`. `agent/services` is the only coordinator.
- An adapter may import the core, never another adapter.
- `cmd/zest` is the composition root: it may import everything and wires concrete adapters into the core.

## Fixing a violation

`scripts/check-arch.sh` (go-arch-lint, deny by default) names the component and the import. Move the code to the layer it belongs to, or add a port so the dependency points inward. Never add a `mayDependOn` entry or a component just to make the check pass: a new cross-aggregate pair is a design decision, so raise it instead of adding it quietly.
