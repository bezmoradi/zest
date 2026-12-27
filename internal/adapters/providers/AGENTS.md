# internal/adapters/providers

The rules of [all adapters](../AGENTS.md) hold too. The text of an API error is untrusted and can hold a key, so read [keys](../../../docs/rules/keys.md) before you return, log or cut any.

- A provider adapter keeps its vendor's specifics to itself: caching, beta headers, API versions, retries, prices and any feature only that vendor has never reach the core. How it asks for an effort level stays in the adapter too.
- `responses/` is the one exception to a folder each: every service that speaks OpenAI's Responses format is one file there with a `Service` value, and the shared files ask that value and never name a service. A field of `Service` exists only while two services differ in it. A new such service is a new file plus its wiring line in `cmd/zest`.
- A loop that sends a request again with something turned off ends as soon as that thing is already off, and returns the server's error.
- **A provider only reads a request.** During `Stream` and `Compact` it reads the request's `Messages` and `Tools` and never changes them or keeps them past the call, so the runner hands over its own slices without copying (about 136 µs and 32 KiB per request at 1,000 messages). A provider that needs to change one builds its own copy.
