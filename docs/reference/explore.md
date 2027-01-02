# The explore tool

`explore` lets the model hand a question about the project to a read-only helper, such as "where is the config file written?". The helper looks through the files and sends back only its answer, so the files it read don't fill the main conversation. It stays open for follow-up questions until the model closes it or the run ends.

## Input

| Field | Type | Meaning |
|---|---|---|
| `question` | string | the question, at most 4,000 characters; the helper sees nothing else of the conversation. Without `helper`, it starts a new helper |
| `helper` | string | an open helper's ID, such as `explore-2`, to send it `question` as a follow-up |
| `close` | string | an open helper's ID, to close it; goes alone, without `question` or `helper` |

## Helpers, follow-ups and closing

- **IDs:** each new helper gets the next ID of the session, `explore-1`, `explore-2` and so on, and its answer ends by naming it: `[explore-2 stays open: send it a follow-up with helper "explore-2" and a question, and close it with close "explore-2" once you have what you need]`.
- **Follow-ups:** a question with `helper` goes to that helper, which keeps its own conversation, so it answers from what it has already read instead of reading the same files again. Each follow-up resends that helper's conversation, so later questions cost a little more than the first; an idle helper costs nothing. Two questions to the same helper in one reply take turns.
- **Closing:** the tool's description tells the model to close a helper with `close` as soon as it has what it needs. As a safety net, every helper still open closes when the run ends: with the final answer, at an error or a limit, when you stop the run with Ctrl+C, and so before `/new`, `/sessions` and exit, which start only between runs. A muted line says which closed, such as `closed the explore helpers explore-1 and explore-3 as the run ended`. Helpers are never reopened on resume.
- **Refused:** a question or `close` for a helper that is closed gets `explore-2 is closed, so it takes no more questions; ask explore without helper to start a new helper`, and one for an ID the session never gave out gets `there is no explore helper explore-9; ask explore without helper to start one`. Neither runs anything. An ID that isn't `explore-` and a number is refused as invalid input.

## How it works

- **A conversation of its own, in the same Zest process.** The helper starts with an empty conversation: Zest's own loop, with its own system prompt, the question as its first message, and no `AGENTS.md` or skills, except that its first `read` or `search` in a folder below the session root sends that folder's instruction files with the result, as in the main conversation, under a cap of the helper's own, 32 KiB or [`instructions.max_bytes`](config.md). It uses the session's provider, and the session's model unless [`explore.model`](config.md) names another model of that provider.
- **Only `read` and `search`.** It can't edit files or run commands, and it reads and searches only inside the project: a path outside is refused. It never asks you anything. A read or search that would ask, such as one of a secret-looking name like `.env`, is refused with that reason, even under autopilot. Any other call that would need approval, such as every read when the session root holds your home folder, isn't run, and its result says the explore helper never asks.
- **Hooks:** your `before_tool` hooks run before each of its reads and searches, as for any call; `turn_end` and `after_tool` hooks don't run for it. The helper never asks, so a call a [hook asks about](hooks.md#a-hook-that-asks) is blocked with the hook's reason.
- **Its answer is the tool's result.** The main turn waits for it like any tool call.
- **Several at once, never capped,** except with a server of yours on this computer: explore calls next to each other in one reply all start together, however many there are, and the main turn waits for the last; their results go back in the reply's order. There is no limit on how many run at once, and no setting for one. A rate-limit answer (HTTP 429) is retried as for any request, and [the wait shows](commands.md#in-the-session) as for one of the main conversation. With a `before_tool` [hook](hooks.md) that covers `explore`, the hook runs for each of those calls first, one after another, and the helpers start together after the last.
- **One after the other with a server of yours on this computer:** such a [server](other-servers.md) often answers one request at a time, so Zest sends the next helper only when the one before has answered, failed or reached a limit. The line above the input says how many wait, such as `2 more explore helpers waiting`; `--print` and JSON Lines say it on stderr. A waiting helper shows its question, asks its hooks and counts its time only when its turn comes, and Ctrl+C ends the waiting ones too: they are never sent.
- **Limits:** none of its own. It follows the session's `agent.max_turns` and `agent.max_tool_calls` ([Configuration](config.md)), counting its own replies and tool calls, so with neither set it has no limit; its tokens count toward the run's cost and spending limit. When helpers running together reach `agent.max_run_cost_usd`, all of them stop, and each result ends with the limit note below. At a limit it is asked for a short summary, like a main run, and the result ends with `[the explore helper stopped at <the limit> before it finished; this is what it found so far]`, such as `its limit of 30 replies`.
- **Ctrl+C** stops every running helper with the turn and closes them all.

It doesn't ask for approval: like loading a skill, it only reads inside the project. The journal records it with the approval source `read-only`.

## Where it shows

- **The terminal UI:** one line with the helper's ID and the question, such as `◎ explore-1 Where is the config file written?`, or `◎ explore-1 follow-up Which function writes it?` for a follow-up, and when it's done, one line with what the helper did, how long that helper took and what it alone cost: `↳ explore-1 answered after 3 calls: search "config", read cmd/zest/config.go, read configs/paths.go · 12s · $0.04`. The amount is left out when it cost nothing or Zest knows no cost, as with [a server that names no price](other-servers.md#cost). A close shows as `◎ close explore-1` and `↳ explore-1 closed`. Its reads and searches don't show as calls of their own, and the answer isn't printed: the model gets it.
- **`--print`:** on stderr, `» explore-1 <question>` (`» explore-1 follow-up <question>`, `» close explore-1`) and, indented by two spaces, `completed: explore-1 answered after …`.
- **JSON Lines and the journal:** one call, the action `kind` `explore` with `helper`, `operation` for a follow-up (`follow_up`) or a close (`close`), and `question`, and its result, the answer ([JSON Lines](jsonl.md), [the journal](journal.md)). The helper's own requests aren't recorded. Its tool calls are in the journal only, under the `explore` call's `parent_call_id` and outside the conversation; the JSON Lines output gets only its extensions' records about them. Its token usage shows as `usage` records of the run. A resumed session holds the answer, not the helper's conversation.
- **A [`before_tool` hook](hooks.md)** gets the action `kind` `explore` with `helper`, `operation` and `question`, as the journal records them.
