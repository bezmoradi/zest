# Other servers

Zest works with any server that speaks OpenAI's Responses API or its older Chat Completions API: a program on your computer that runs models, such as Ollama or LM Studio, a gateway to the models of many companies, such as OpenRouter, or a server of your company. You give it a name, and it is a provider like the built-in ones.

## Add a server

Choose `Other server`, the last row of the provider list, on the [welcome screen](commands.md#the-welcome-screen) or in `/provider`, and fill in three fields:

- **Name:** what you call it, such as `my-server`: 1 to 32 lowercase letters, digits and hyphens, starting with a letter.
- **Address:** where it listens, such as `http://localhost:11434`. Without a path, Zest asks at `/v1` first, then at the address as you typed it. The address must begin with `https`; `http` is allowed only to this computer.
- **API key:** stays empty when the server needs none.

Zest then reads the server's list of models, and you choose one. A server without a list lets you type the model's name.

**The test message:** before anything is saved, Zest sends the model one short message with one small tool, and asks for an answer of at most 64 tokens. Zest shows what it cost when the server says so. This shows that the address, the key and the model work together, and finds the format the server speaks for this model: Zest tries Responses first, and Chat Completions when the server refuses that format or refuses tools in it. A server may need a different format for each model, so Zest tests each one the first time you choose it. When the test fails, nothing is saved, and Enter tries again.

When nobody says how much the model can see at once, Zest asks you for the number of tokens. [Context size](#context-size) says where to find it.

You can also write the table by hand:

```toml
schema_version = 1

[provider]
name = "my-server"

[provider.my-server]
base_url = "http://localhost:11434/v1"
model = "qwen3-coder:30b"

[provider.my-server.models."qwen3-coder:30b"]
api = "responses"
context_window = 65536
```

`api` is `"responses"` or `"chat"`, for Chat Completions. Without it, Zest doesn't know what the server speaks for this model. It then sends the test message before a session opens and adds the key itself, whichever way the session names the model: the config file, `--model`, `--resume`, `--continue` or a choice in `/sessions`. `zest --print` and `zest acp` can't ask, so they stop and name the key to set. [Every key](config.md#every-key) has the rest: `api_key_env`, `key_source`, `effort`, `max_retries`, `max_retry_wait_seconds` and `silence_timeout_seconds`.

**A gateway with only Anthropic's Messages API** doesn't fit here. Use the built-in Anthropic provider with the gateway's address. Name a variable for the gateway's own key **first**, since the gateway would otherwise get your Anthropic key:

```toml
schema_version = 1

[provider.anthropic]
api_key_env = "GATEWAY_API_KEY"
key_source = "env"
base_url = "https://gateway.example.com"
```

Zest then counts Anthropic's prices, whatever the gateway charges.

## Change or remove it

In the list of `/provider`, on the server's row:

- **`K`** changes its key. Zest checks the new one with a test message, since many servers show their list of models to anyone.
- **`X`** removes the server, after a question: its table in the config file and the key files Zest wrote for it. The server in use can't be removed. A key in the system keychain is deleted only when the server uses the keychain now; the question says how to find one from before.

`/model` lists the server's models. The first time you choose one, Zest tests it, as it did when you added the server.

## The key stays with the address

A key you enter belongs to the server's name **and** its scheme, host and port. When either changes, Zest finds no key and asks for it again, so a key never reaches another server ([keys.md](keys.md#a-server-of-your-own)). Zest doesn't follow a redirect, and says where it would have gone.

A variable you name yourself with `api_key_env` is different: Zest sends its value to whatever address the server's table has, as with the built-in providers. When you change the address, check the variable too.

A project can't add, change or choose a server: Zest reads servers only from your own config file.

## Context size

The model has to see Zest's instructions, the files it reads and your conversation at once. Zest takes the first of these:

1. the size the running server reports for the loaded model;
2. `context_window` in the config file;
3. the size in the server's list of models;
4. your answer to Zest's question, which it saves as `context_window`.

Zest asks after the test message, or after the first answer of a session when the size is still unknown then. While nobody has told it the size, for example because you pressed Escape, it compacts the conversation at about 24,576 tokens, three quarters of a context of 32,768. `zest --print` and `zest acp` can't ask: they say this once and name the key to set.

To change a size you typed, choose the model in use again in `/model`: Zest asks for the size, with the present one in the field. Enter saves the new size, which counts from the next message, and Escape keeps the old one. A size in the config file counts even when the server names another; without `context_window` there, the server's own counts again.

A server that doesn't answer the question for the loaded model's size within 2 seconds isn't asked again in this session. One that answered before is asked again after a minute.

Ollama starts a model with a small context on many computers. Set `OLLAMA_CONTEXT_LENGTH=64000` for the server, and start it again. In LM Studio, choose the context length when you load the model. When a model has too little context for Zest's instructions, the run stops and says so.

Some servers, Ollama among them, don't refuse a chat that is too long: they leave out its oldest messages and say nothing, and the model forgets what you agreed. Zest notices this by the server's count of the tokens, when it stays level while the chat grows or is far below what Zest sent, and says so once a session. Give the model more context then, or start a new session. A server that sends no count can't be checked, and the chats of explore helpers, reviewers and agents aren't.

## Cost

Zest counts what the server says an answer cost, else the prices in its list of models. When there is neither, the cost is unknown, also with a server on your own computer, since it may pass your messages on to a paid model. The line under the input then shows no amount, and `/status` says that the cost is unknown. When only some answers told their cost, Zest says `at least` before the sum. [JSON Lines](jsonl.md) has `cost_unknown`, and a [spending limit](config.md#the-limits-of-a-run) can't stop the run: limit the replies with `agent.max_turns` instead.

## What differs

- **Web search:** none. Commands can still reach the network, after your approval.
- **Tools:** Zest needs a model that can use tools. Models that the server's list marks as unable to aren't shown.
- **Thinking:** a model's thinking goes back to the same server and model with the next request, as the server sent it, and to no other.
- **Fields a server refuses:** when it refuses a field Zest can do without, such as a cache key, Zest sends the message again without it.
- **The list of models:** when the server asks Zest to wait or fails for the moment, Zest asks for the list again [as for any request](contracts.md#provider-errors). When it still gets none, it goes on without the list and writes the reason to `zest.log`; what only the list says, such as a price, is then unknown.
- **Silence:** Zest waits 90 seconds for a server that sends nothing, or 5 minutes for one on this computer, which may be loading a model.
- **Slow models:** when 3 seconds pass without a first word, the line above the input says how much the model has to read, such as `waiting for the model to read about 12,000 tokens`: Zest's estimate of what is new since the last answered request, or of everything when this model hasn't answered yet, as after `/reload`, a resume or a compaction. When Zest sends a request again because the server refused it, as one that is still loading a model does, the 3 seconds start again. The text goes at the first word of the answer or of the model's thinking.
- **One request at a time:** a server on this computer, at `localhost`, `127.0.0.1` or `::1`, often answers one request at a time, so Zest sends it no second one while it still answers. [Explore helpers](explore.md) run one after the other. A message you send while the [builder](builder.md) works goes out between two of the builder's answers, and after 3 seconds the line above the input says `waiting for the server to finish another answer`. The time for **Silence** starts when the request is sent.
- **Images:** the limits are [Anthropic's](images.md), and a model whose list entry takes no images gets none.

## What the messages mean

| Message | What to do |
|---|---|
| `the server doesn't speak a format Zest knows` | The server has neither the Responses API nor Chat Completions at this address, or refused both for this model; the message has both answers. Check the path, or update the server. |
| `<model> can't use tools, which Zest needs` | Choose another model. |
| `the server asks for an API key, and Zest has none for it` | Press `K` on the server in `/provider`, or run `zest key set` in the shell. |
| `the server doesn't allow this request with the API key Zest sent`, or `… without an API key` | The server's own words follow. Often your account there may not use this model: choose another one with `/model`. |
| `<model> has <n> tokens of context, too few for Zest` | Give the model more context on the server, then start it again. When you typed the size yourself and it was too small, [type it again](#context-size). |
| `<server> seems to leave out earlier parts of this chat without saying so` | Give the model more [context](#context-size) on the server, or start a new session. |

## Your data

Everything the model reads goes to the server you named. What it keeps, and whether it passes your messages on, is up to whoever runs it.
