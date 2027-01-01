# What the model sees, and when

The model remembers nothing by itself. Each request holds the whole conversation again, so what stands in it costs tokens every time, though [what the provider has cached costs less](../guides/providers.md#what-it-costs). A new session knows nothing of earlier ones: it starts with the first four rows below.

"Until compacted" means until a [compaction](config.md#compaction) puts a summary in the place of the older messages.

| What | When the model gets it | How long it stays | Who decides, and how to see or change it |
|---|---|---|---|
| **System prompt:** your system, the shell, the session's folder and start date, and how approvals, modes and `/undo` work | with each request | the whole session | Zest. It has no setting; [`--trace`](trace.md) shows it |
| **Tool definitions,** your [command tools](command-tools.md) and [extensions'](extensions.md) tools included. All [MCP](mcp.md#tools) tools together are one `toolbox` | with each request | the whole session | You, by what you set up. `/context` shows their size |
| **Instruction files:** your own and the project's `AGENTS.md` and [the like](files.md#instruction-files) | with your first message; a subfolder's with the first `read`, `search` or `edit` there | the whole session: sent again after a compaction | You. `/context` lists them. Edit one, then type `/reload` |
| **The list of [skills](skills.md#what-the-model-sees):** names and descriptions | with your first message | the whole session: sent again after a compaction | You. `/skills` lists them |
| **A skill's instructions** | when the model loads the skill, or you type `/<name>` | until compacted; one that started the current task is sent again with it | The model or you |
| **Your messages,** with [images](images.md), piped text and what [an editor](acp.md) attaches. `@path` attaches only an image: of any other file the model gets the path | when you send them; [during a run](commands.md#messages-during-a-run), after the step in progress | until compacted. A compaction in the middle of a task sends [all your messages of that task](config.md#compaction) again, word for word, without their images | You |
| **The model's answers, tool calls and thinking** | with each later request | until compacted. With OpenAI, Grok and servers you added, thinking goes back only to the model that wrote it | The model |
| **Tool results:** files, command output, MCP results | after the call | until compacted | The model asks for them, and you decide on [the calls that ask](commands.md#why-zest-asks). [Long output is cut](config.md#where-output-is-cut), and the model can read the rest from a file |
| **[Web](web.md) results** | while the provider writes the answer | until compacted | The model searches by itself; `web.enabled = false` turns that off |
| **[Hooks](hooks.md#what-a-hooks-result-does) and [filters](extensions.md#output_filter):** a hook that fails adds its output, and a filter replaces a tool's result before the model gets it | with the result, or as a message when the model ends its reply | until compacted | You: `/hooks`, `/extensions` |
| **[A command you ran with `!`](commands.md#your-own-shell-commands)** and its output | with your next message | until compacted | You. With `!!` the model never gets it |
| **Answers of helpers** ([below](#conversations-of-their-own)) | an explore helper's and the builder's when they end; an agent's and a `/review`'s with your next message | until compacted | You start agents and reviews, the model the others |
| **News from Zest:** a mode or a tool that changed, a new day, an undo, a background command that ended | with your next message, or between two steps | until compacted. Read-only or builder mode, while on, is then said again | Zest; `/export` shows some of it, `--trace` all |
| **[Session notes](config.md#session-notes):** what you agreed and what comes next | when the model writes them; again after a compaction, when you resume and when you [fork](commands.md#fork) | the whole session | The model writes them, `/notes` shows them |
| **A compaction's summary** | with each request after it | until the next compaction | It comes by itself when the context fills up, or with `/compact <focus>`. The model can still [look up the older messages](read.md#the-older-part-of-a-conversation) |

A resumed session sends its conversation again as it was, and then what changed since, such as an instruction file or a tool.

## Conversations of their own

Each of these starts without your conversation, and yours gets only its answer or report:

- **[An explore helper](explore.md)** gets the model's question and the instruction files of the subfolders it looks into.
- **[The builder](builder.md#what-each-side-gets)** gets the task the main model writes, the instruction files, the skills and notes of its own. It keeps its conversation from one build to the next.
- **[A `/review`](review.md#who-reviews)** gets the change, the latest prompts you typed in this session, and the project's instruction files, never a local one.
- **[An agent](agent.md)** gets its file, your task and the instruction files.
- **An extension** you gave the [`model` door](extensions.md#what-the-doors-give) can also send the model requests of its own. They hold only what the extension puts in them, and are part of no conversation.

## What the model doesn't get

- **[Zest's API keys](keys.md#where-zest-hides-the-key).** A key goes to the provider as the request's sign-in, not as text. Zest hides one it finds in your message or in a tool's result.
- **A private command,** typed with `!!`, and its output.
- **Anything nobody put there.** Zest sends no list of your files, no git status, no environment variables and no other session by itself. The model learns of them only from you or from a tool call.

## Make it forget something

- **Something said or read in this session:** `/new` starts an empty conversation, and [`/fork`](commands.md#fork) goes back to before one of your prompts, the session notes too. `/compact` isn't enough: the summary can keep it, and the model can look up the older messages.
- **A rule from an instruction file:** take it out of the file, then type `/reload`. Your next message brings the files as they are now and says that they replace the earlier ones. Only `/new` leaves the old text out altogether, and a subfolder's file that was already sent holds until then.
- **An agreement in the session notes:** say what holds instead. The model marks the old one as replaced; [no agreement is ever deleted](config.md#session-notes). `/new` starts without notes.

## See it for yourself

`/context` shows how full the context is and [what fills it](commands.md#what-context-counts). `/export` writes the conversation to a file. `zest --trace` records [each request exactly as sent](trace.md).
