# The ask_user tool

`ask_user` lets the model ask you one question and wait for your answer, when a decision is yours and it can't find the answer itself, such as which of two databases a new service should use.

## Input

| Field | Type | Meaning |
|---|---|---|
| `question` | string | the question, one line of at most 500 characters |
| `choices` | array | 2 to 6 choices, no two with the same `text` |
| `choices[].text` | string | the choice, one line of at most 100 characters |
| `choices[].detail` | string | one line more about it, at most 200 characters; optional |

A question outside these limits, with a control character or with an unknown field never reaches you: the model gets the reason and can ask again.

## Answering

The terminal UI shows *Question from the model*, the question, its choices, a row for an answer of your own, and the line `Written by the model. Your answer goes back to it as words and allows nothing.` The [keys](commands.md#at-a-question) pick a choice or send what you typed, up to 4 KiB.

- **Esc closes the question without an answer.** The model is told so, and told not to ask it again: it goes on without the answer and says what it assumed, or ends its turn.
- **Ctrl+C stops the run,** as at any prompt.
- **The question waits as long as you need,** also under autopilot, which never answers it. You get a [notification](config.md#desktop-notifications) for it.

## An answer allows nothing

Your answer goes to the model as words of yours, and does nothing else. It approves no call, adds no rule and changes no mode. If the model asks `Allow git push?` with the choices `Yes` and `No`, your `Yes` runs nothing: a `git push` it then calls is judged as if it had never asked, and Zest asks you itself where it would have.

Zest's own questions never say that they come from the model, and they show the command, the change or the file they are about.

## Who can ask

| Where | The model can ask |
|---|---|
| The terminal UI, also in read-only mode, under autopilot and in the main conversation of [builder mode](builder.md) | yes |
| [An editor over ACP](acp.md#questions-from-the-model) that takes forms | yes |
| An editor that doesn't, and `zest --print` | no: it isn't offered the tool, so a run never waits for an answer |
| The [builder](builder.md), [explore](explore.md) helpers, [`/review`](review.md) and [agents](agent.md) | no: they report to the conversation that started them |

A session that goes on somewhere else, such as one from `zest --print` that you continue in the terminal UI, tells the model with its next message that the tool is there now or gone.

## Several calls in one reply

Calls run in the order the model wrote them. Those before a question finish first, and those after it wait for your answer. [Allowing several calls at once](commands.md#several-calls-at-once) stops at a question: no call behind it can be allowed before you answered.

## Where it shows

- **The transcript** shows the question and, under it, your answer. [`/export`](commands.md#exporting-the-conversation) writes both, with the choices. A resumed session sends them to the model again, but shows only your last messages, as for every call; an editor gets them with the replayed session.
- **The [journal](journal.md):** a call with the action `kind` `question`, its `question` and `choices`, and the answer in its result. The decision's source is `question`.
- **[Hooks](hooks.md)** get the call as they get any other, with the tool name `ask_user`, so a `before_tool` hook can refuse a question.
- **A question that was open when Zest ended** counts as *not run (interrupted)*. Nothing asks it again by itself.
