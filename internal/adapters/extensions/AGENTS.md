# internal/adapters/extensions

`wazero/` runs an extension and answers its doors. `network/` opens every connection an extension gets, and nothing else here may: `repocheck wasm` refuses an import of a network package anywhere else in this folder, and only `wazero/` may import `network/`.

## A new kind of connection

1. **The core decides.** Add a permit type in `internal/core/agent/domain/connections.go` and a method of `DoorRequest` that gives it out. The method uses `DoorRequest`'s own extension, with all its grants; never pass it a list of hosts. It also checks the closed doors and the limits, and counts. A permit's fields stay private, and an empty one, an ended one or one for another socket returns an error, never its content. A permit to connect, listen or accept opens one socket and no second. A reply permit holds for one socket and one address and may be used again while that socket is open.
2. **`network/` connects.** Add a function that takes the permit, gets the address from it and from nowhere else, and calls `End` when opening fails and when the connection closes. Return a type of this package with private fields, never a `net.Conn`, an `http.Client` or a transport: whoever holds one of those can reach another host.
3. **`wazero/` translates.** It decodes the request, asks for the permit, records the use and turns the core's refusal into the answer. It decides nothing about hosts, handles or which operations count. It compares no size, time or count of a request, an answer or a module with a limit of ours: `door-limits.go` and `extension-description.go` in the core do, and give the words of the refusal. Only what a protocol sets, such as the largest UDP datagram, stays here.
4. **Ask again wherever the address can change** on the way, as `RoundTrip` does for each redirect.

Connecting needs a port from 1 to 65535, while listening also takes 0, for any free port. These are two rules, not a mistake. A name that leads to a private address stays allowed.
