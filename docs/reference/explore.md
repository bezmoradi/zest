# The explore tool

`explore` lets Claude hand one question about the project to a read-only helper, such as "where is the config file written?". The helper looks through the files and sends back only its answer, so the files it read don't fill the main conversation.

## Input

| Field | Type | Meaning |
|---|---|---|
| `question` | string, required | the question, at most 4,000 characters; the helper sees nothing else of the conversation |

## How it works

- **A conversation of its own, in the same Zest process.** The helper starts with an empty conversation: Zest's own loop, with its own system prompt, the question as its first message, and no `AGENTS.md` or skills. It uses the session's model and provider.
- **Only `read` and `search`.** It can't edit files or run commands, and it reads and searches only inside the project: a path outside is refused. It never asks you anything. A read or search that would ask, such as one of a secret-looking name like `.env`, is refused with that reason, even under autopilot. Any other call that would need approval, such as every read when the session root holds your home folder, isn't run, and its result says the explore helper never asks.
- **Hooks:** your `before_tool` hooks run before each of its reads and searches, as for any call; `turn_end` and `after_tool` hooks don't run for it.
- **Its answer is the tool's result.** The main turn waits for it like any tool call. Calls in one reply run one after another.
- **Limits:** none of its own. It follows the session's `agent.max_turns` and `agent.max_tool_calls` ([Configuration](config.md)), counting its own replies and tool calls, so with neither set it has no limit; its tokens count toward the run's cost and spending limit. At a limit it is asked for a short summary, like a main run, and the result ends with `[the explore helper stopped at <the limit> before it finished; this is what it found so far]`, such as `its limit of 30 replies`.
- **Ctrl+C** stops it with the turn.

It doesn't ask for approval: like loading a skill, it only reads inside the project. The journal records it with the approval source `read-only`.

## Where it shows

- **The terminal UI:** one line with the question, such as `◎ explore Where is the config file written?`, and when it's done, one line with what the helper did, how long it took and what it cost: `↳ explore answered after 3 calls: search "config", read cmd/zest/config.go, read configs/paths.go · 12s · $0.04`. Its reads and searches don't show as calls of their own, and the answer isn't printed: Claude gets it.
- **`--print`:** on stderr, `» explore <question>` and, indented by two spaces, `completed: answered after …`.
- **JSON Lines and the journal:** one call, the action `kind` `explore` with `question`, and its result, the answer ([JSON Lines](jsonl.md), [the journal](journal.md)). The helper's own requests and tool calls aren't recorded; its token usage shows as `usage` records of the run. A resumed session holds the answer, not the helper's conversation.
- **A [`before_tool` hook](hooks.md)** gets the action `kind` `explore` with `question`.
