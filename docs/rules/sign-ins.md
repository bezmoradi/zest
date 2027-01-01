# Sign-ins and files of secrets

A sign-in's tokens are keys, so [keys](keys.md) holds for them too.

## Sign-ins through a browser

These are the rules of `internal/adapters/browserlogin` and of the code that calls it.

- A login calls `Listen` with its callback path, builds its address from `RedirectURL`, waits in `Ask`, reads the answer with `Refusal`, and calls `Close`. `Ask` also opens the browser with the environment you give it and tells the `Screen` when that fails, at once, since the user is waiting. What differs between services stays with the caller: the address, state, nonce and PKCE, the exchange of the code, and the file's format.
- A callback counts only while `Ask` waits, and only with a state of the address `Ask` opened. Any other gets a 4xx page and is never kept for a later `Ask`, so neither a stray page nor a reloaded tab ends or spoils a sign-in. The address must hold a state; `Ask` refuses one without it. A refusal without a state doesn't count either, since any page can send one: `Ask` says once, in its own words and with none of the refusal's text, that one arrived and that Zest still waits.
- `Ask` returns every value the browser brought, since a service may add its own. It has compared the state, so call `Refusal`, then use the code.

- The ChatGPT sign-in runs only with OpenAI's own address or one on this computer, where Proctor's stand-in listens, on loopback and in containers alike. `refuseOtherAddress` in `cmd/zest/chatgpt.go` checks it before the browser opens. Don't pin the sign-in to OpenAI's server instead: a token of the real one would then belong to requests that go elsewhere.

## Files of secrets

These are the rules of `internal/adapters/privatefile` and of the code that calls it.

- `File.Update` holds the file's lock while its function runs. Renew a token inside it, after looking at what the file holds now, so that two Zests never use one refresh token twice.
- The key store uses `Replace` and `Remove`, which take no lock: a key is replaced whole and never depends on what the file held, so a refused file, such as one others can read, can still be replaced.
