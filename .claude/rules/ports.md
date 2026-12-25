---
paths:
  - "internal/core/*/ports/**"
  - "internal/core/contracts/**"
  - "internal/adapters/**/*.go"
---

# Ports

- **A port promises only what every implementation can keep.** The provider port must fit other AI labs' APIs too, so it offers one streaming call that returns a complete response or nothing, plain message blocks, and opaque provider data the core stores and returns unchanged but never reads. A vendor-only feature stays inside its adapter.
- **One port per file**, named `<name>.interface.go` in kebab case: `provider.interface.go`, `tool-registry.interface.go`.
- **Plain names**: `Provider`, `ShellRunner`, not `ProviderInterface` or `IProvider`.
- **No fixed list of implementations in the core.** A session has one provider, which `cmd/zest` builds from its table of providers and hands over as the `Provider` port. Tools register through the registry in `internal/adapters/tools`, which rejects a nil value, an empty name and a duplicate name. The core never has an enum or switch over vendor names.
- Adding an implementation of an existing port means a new adapter folder plus one wiring line in `cmd/zest`, or, for a model service that speaks OpenAI's Responses format, a new file with its `Service` value in `providers/responses` plus that line. If that would need a change to the core, another adapter or `.go-arch-lint.yml`, the port is wrong: fix the port first.
- **A provider only reads a request.** During `Stream` and `Compact` it reads the request's `Messages` and `Tools` and never changes them or keeps them past the call, so the runner hands over its own slices without copying (about 136 µs and 32 KiB per request at 1,000 messages). A provider that needs to change one builds its own copy.
