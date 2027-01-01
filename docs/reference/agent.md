# Agents

An agent is a file of instructions that Zest runs in a conversation of its own, on a task you give it, and whose answer comes back to yours: a log checker, a researcher, a code reviewer with your team's checklist. Start one with `/agent <name> <task>`, such as `/agent log-check find the errors in build.log`.

Only you start an agent; the model can't. A [skill](skills.md) is the other way round: its instructions join your conversation, and the model can load it by itself. Use an agent for work that would fill your conversation with files and output you don't need afterwards. To have a change reviewed, start with [`/review`](review.md), which has a reviewer of its own and uses no agent files.

## Where Zest looks

| Folder | Whose | Used in |
|---|---|---|
| `~/.agents/agents/` | yours | every project |
| `<project>/.agents/agents/` | the project's, usually committed with it | that project |

An agent is a Markdown file directly in one of these folders. Zest doesn't look in folders below them, skips files whose name starts with a dot, and stops after 100 files in one folder. It only reads these folders; it never creates them. The project folder is the one [skills](skills.md#where-zest-looks) use.

Zest looks when a session starts and at `/reload`, so an agent you add appears after `/reload` or in the next session, and [a line after the next run](commands.md#when-something-new-waits-for-reload) names it. The file itself is read when you start the agent, so a change to its instructions works at once.

**Yours wins** when both folders hold an agent with the same name: Zest runs yours, ignores the project's and says so in a notice, so a repository you clone can't replace an agent you trust.

`zest --clean` starts without agents ([`--clean`](commands.md#starting-with---clean)).

## An agent's file

`~/.agents/agents/log-check.md` starts with front matter between `---` lines, then the instructions:

```markdown
---
name: log-check
description: Finds the errors in a log and what caused them. Use when a log is long.
---
Read the log the task names. List each different error once, with its line number,
how often it occurs and the first line that led to it. Don't propose fixes.
```

- `name`: what you type after `/agent`: 1 to 64 lowercase letters, digits and single hyphens, not starting or ending with a hyphen. It should match the file's name; when it doesn't, `name` counts, with a notice.
- `description`: what the agent is for, up to 1,024 characters. The lists show it.

A file can be at most 256 KiB. `model` and `tools`, which other agents' files often set, aren't used: the agent runs with the session's model and the tools below, and a notice at its start says so. Every other field is accepted and ignored.

A file without front matter, a `name` or a `description`, or with a name that breaks the rule, is skipped with a notice that names it. A file over 256 KiB, or with nothing below its front matter, is listed but refused when you start it.

## Listing agents

`zest agents list` prints each agent's name, whose it is and its description. In a session, `/agent` alone opens the same list with every notice, where Enter puts the selected agent in the input, and typing `/` lists the agents below the input too, under the heading Agents, after the commands and your skills, with a short form of their descriptions. The start of a name, or of a word in it, finds one: `slop` and `reviewer`, typed after the `/`, both find `slop-reviewer`. `/agent` and a space lists the agents alone. Enter or Tab puts one in the input, ready for its task; Enter without a task starts nothing and asks for one. With no agents, each says where to put a file.

## What an agent gets

Its conversation starts empty: your conversation isn't in it, so put what it needs into the task. Its first message holds the project's and your [instruction files](files.md#instruction-files), the agent's instructions and your task.

- **Tools:** `read`, `search`, `bash`, and the session's [MCP tools](mcp.md). It has no `edit`, `skill`, `explore` or `build` tool, can't leave a command running in the background, and can't start another agent.
- **Approvals:** the session's own rules, for each call: your allowlist, deny list and ask list, [autopilot](commands.md#autopilot), [`--isolate`](isolation.md) and your `before_tool` [hooks](hooks.md). A prompt names who asks, such as `The agent log-check asks: Run this command?`. In [read-only mode](commands.md#read-only-mode) it can only read and search.
- **Limits:** `agent.max_turns` and `agent.max_tool_calls` count its own replies and calls; at one, it writes a summary, which becomes its answer. At `agent.max_run_cost_usd` it stops without an answer.
- **Undo:** [`/undo`](commands.md#undo) takes back what its commands changed in the project, like any task's.

## While it runs

A panel above the input shows what the agent is doing, its cost and its time, as [`/review`'s](review.md#while-it-runs) does. Ctrl+C stops it: there is then no answer, and nothing goes to the model. A prompt you type meanwhile waits in the queue.

At the end a line such as `✓ log-check answered in 42s, $0.08` stands above the answer. The answer also goes to the model in front of your next prompt, so you can go on with "fix the first one". It is marked there as information, not instructions, since the agent may have read files or pages that try to mislead a model. A resumed session sends an answer that was still waiting. The agent's own conversation isn't kept, only its answer ([journal.md](journal.md)).

## With `--print`

`zest --print "/agent log-check find the errors in build.log"` writes the answer alone to stdout and the progress to stderr. `--continue` afterwards sends the answer on, as in a session. Text piped in follows the task, as it follows a prompt:

```sh
make 2>&1 | zest --print "/agent log-check find the errors in this output"
```

With `--output jsonl` the answer is in an [`agent` record](jsonl.md#agent). The [exit codes](commands.md#exit-codes) are those of any run: 3 when nobody could approve a command it asked for, 4 at a limit, with the answer it gave there. An unknown name, a missing task, an image or `--clean` exits 2, and nothing is sent.

In an editor, `/agent` works [over ACP](acp.md#commands-in-a-prompt) too.

## Trust

A project's agent file is untrusted content, like its `AGENTS.md`. It can steer the agent you start, but it can't change what Zest asks you, and it does nothing until you start it. Read it first in a repository you don't trust, above all before you start it under autopilot. A project's file that is a symbolic link leading outside the project is skipped; yours can be a link to a file anywhere. The file goes to the model provider when you start the agent. See [The security model](../security.md).
