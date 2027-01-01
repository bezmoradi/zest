# Skills

A skill is a folder of instructions, and sometimes scripts and other files, that teaches the model one task, in the [Agent Skills](https://agentskills.io/specification) format other coding agents read too. Zest tells the model each installed skill's name and description; the model loads a skill's instructions only when a task calls for it.

To run instructions in a conversation of their own instead, write an [agent](agent.md).

## Where Zest looks

Zest brings one skill of its own, [`zest`](#the-built-in-skill). It looks for others in two folders, and nowhere else:

| Folder | Whose | Used in |
|---|---|---|
| `~/.agents/skills/` | yours | every project |
| `<project>/.agents/skills/` | the project's, usually committed with it | that project |

`zest --clean` starts without any skill: no skills list, no `skill` tool and no `/<skill>` commands ([`--clean`](commands.md#zest)).

The project folder is the one `AGENTS.md` loading uses: the nearest folder at or above the session root that holds `.git`, or the session root when there is none. When the session root is your home folder, or a symbolic link makes the two the same folder, it counts as yours.

A skill is any folder inside one of these that holds a file named exactly `SKILL.md`, up to four levels down, so `~/.agents/skills/write-docs/SKILL.md` and `~/.agents/skills/team/write-docs/SKILL.md` are both found. A folder whose file has the same name in other letters, such as `skill.md`, is skipped with a notice, also on macOS, where the two names open the same file, so a skill that works on your Mac works on Linux. Zest skips `.git` and `node_modules`, doesn't look inside a skill's own folder for more skills, and stops after 2,000 folders or 100 skills in one of the two places. It lists at most 100 skills, yours first. Zest only reads these folders; it never creates them.

Zest looks when a session starts, when you open one again and at `/reload`. A skill you add appears in the open session after `/reload`, and in the next one; [a line after the next run](commands.md#when-something-new-waits-for-reload) names it until then. A session whose skills changed then sends the model the new list with its next message, the project's skills too; the skill tool reads each skill's files as they are now.

## A skill

`SKILL.md` starts with YAML front matter between `---` lines, then the instructions:

```markdown
---
name: write-docs
description: Writes and reviews engineering documents. Use when asked for a README, ADR or changelog.
---
Start with the reader's question, then answer it in as few words as that takes.
```

Zest uses three fields:

- `name`: 1 to 64 lowercase letters, digits and single hyphens, not starting or ending with a hyphen, matching the folder's name.
- `description`: what the skill does and when to use it, 1 to 1,024 characters. The model picks skills by this text alone.
- `disable-model-invocation`: `true` makes the skill a command only, which only you can start ([below](#starting-a-skill-yourself)); `false`, the default, lets the model load it too. Any other value counts as `true`, with a notice.

The other fields the format defines (`license`, `compatibility`, `metadata`, `allowed-tools`) are accepted and not used. `allowed-tools` grants nothing: every `bash` call still asks as usual.

Zest reads the YAML that front matter needs: `key: value` lines, quoted values, values over several indented lines, `|` and `>` blocks, and comments. A value with a colon in it, such as `description: Use when: the user asks`, is read as text, as other agents read it. What it can't read, it reports:

| Problem | What Zest does |
|---|---|
| no front matter, front matter Zest can't read, no `name` or no `description` | skips the skill, with a notice |
| a `name` that breaks the naming rule | lists it under its `name`, with one notice that says it can't be started as a command |
| a `name` that differs from the folder's name | lists it under its `name`, with a notice |
| a `description` over 1,024 characters | lists its first 1,024, with a notice |
| two skills with the same name in one of the two places | uses the first it finds, with a notice |

Each notice starts with the skill's name, or with its folder's name when Zest couldn't read the name. Notices appear when the session starts, on stderr with `--print`, and again in `/skills`. [`zest skills list`](commands.md#zest-skills) shows them in the shell, without a session.

## Yours and the project's with the same name

When `~/.agents/skills` and the project both hold a skill with the same name, **yours wins**: Zest lists and loads yours, ignores the project's and says so in a notice. Other agents let the project's win; Zest doesn't, so a repository you clone can't replace a skill you trust with its own instructions.

## The built-in skill

`zest` is a guide to Zest itself: the commands of the session, its keys, every setting with its default, and a line for each `zest` command of the shell. The model loads it when you ask about Zest, such as "how do I change the theme?" or "why did you ask?", or how to make the best use of it, and you can start it yourself: `/zest which key adds a line?`. `/zest` alone has the model lead you through [your first task](../guides/getting-started.md#your-first-task), one step at a time. Until you have started it once, each new session reminds you of it under its first lines: `Not sure how to do something in Zest? Type /zest and your question`. A resumed or forked session doesn't, nor one with `--clean` or with a `zest` skill of your own. Ask for something to be added to Zest, such as `add a command /standup to yourself`, and the guide has the model build it: [a command, a tool, a check or a theme](../guides/what-to-use.md#add-something-to-zest). The guide also tells the model to name the main risk of what it suggests, and never to ask you for a key. Zest writes the guide from its own help when it is loaded, so it always fits the version you run.

For how something works, the guide lists this documentation: the guides, the reference pages and the security model of your version, which are part of the program, and the full help of the `zest` command. The model opens one with the `skill` tool, such as `reference/hooks.md`, or only a section of it, such as `reference/commands.md#undo`, without the network and without asking. A document over 64 KiB gives its opening and the list of its sections instead.

Only its name and description go with each request, in the `skill` tool's description. It isn't in the `<skills>` block, has no folder, and `/skills` lists it under "Built into Zest". A skill of yours named `zest` replaces it, and `/help` then leaves out `/zest`. A project's skill of that name doesn't: Zest ignores the project's and says so in a notice.

## What the model sees

The first message of a new session, and the first message after each [compaction](config.md#compaction), holds, after the `AGENTS.md` block, a `<skills>` block with each skill's name, whether it is yours or the project's, and its folder, and a few lines on when to load one. It isn't in the system prompt, so the prompt cache keeps working. With no skills installed, or only skills that are a command only, there is no block; the skill tool then offers the [built-in skill](#the-built-in-skill) alone.

The model loads a skill with the `skill` tool:

- With a skill's `name`, it gets the instructions in `SKILL.md` without the front matter, the skill's folder, and the names of up to 50 other files in the folder, which it doesn't read.
- With `file` as well, a path relative to the skill's folder such as `references/guide.md`, it gets that file.

The tool only reads, so it runs without asking, and the session shows one line, such as `↳ loaded skill write-docs`, or `↳ loaded skill deploy (yours; the project's is ignored)` when the project has a skill of the same name. It refuses an absolute path, a path whose `..` parts, once resolved, lead outside the skill's folder (`references/../guide.md` is `guide.md` and is read), and a file whose path, symbolic links followed, leads outside it. In a project skill it also refuses a file with a secret-looking name, such as `.env`, and one in Zest's own config and state folders, by its own path or where its symbolic links lead; the model can ask for such a file with the `read` tool, which asks first. It reads at most 64 KiB of an installed skill's file and only UTF-8 text. A skill's scripts run through `bash`, which asks before each command as usual.

Once the conversation is compacted, the skills the model loaded are no longer in it; the model is told it can load one again.

## Starting a skill yourself

Type `/<name>` with any arguments after it to start a skill yourself, in the session or with `--print`: `/write-docs the README`, or `zest --print "/write-docs the README"`. Zest reads the skill's `SKILL.md` then and sends its instructions, in the form the skill tool gives them, as your message, with a line that says they needn't be loaded again, so the model follows them without a tool call:

- `$ARGUMENTS` in the instructions is replaced by the arguments, everywhere it appears.
- Without `$ARGUMENTS`, a line `ARGUMENTS: <arguments>` is added at the end; with no arguments, nothing is.

An [image](images.md) attached to the line, as a chip or a path among the arguments, is sent with the skill's instructions, as it would be with a prompt.

The session shows the line you typed and `loaded skill <name>`; `--print` writes `» loaded skill <name>` to stderr, once, also when the model loads the skill again all the same, and `--output jsonl` gives the typed line as the `user_message` text. The journal keeps both the line you typed and the text sent, so the prompt history, the session list, a resumed session's transcript and `/export` show what you typed, and a resumed session sends the model the same text again.

Typing `/` lists the skill commands under the heading Skills, after Zest's own commands, and those you use often [at the top](commands.md#the-list-of-commands) too, each with a short form of its description: the first sentence, without when to use the skill, up to 80 characters. A longer one ends at a comma, or between words with `…`. `/skills` shows the whole text. During a run, a skill command waits in the queue like a prompt.

A skill whose `name` is a command of an [extension](extensions.md#a-name-that-is-taken) can't be started this way either: `/<name>` opens the extension's screen, and Zest says so at start, in `/skills` and in `zest skills list`.

A skill whose `name` is one of Zest's own commands, such as `help` or `agent`, can't be started this way: `/help` stays Zest's, `--print "/help"` and `zest "/help"` exit 2 and send nothing, `/skills` says why, and the model can still load the skill. The same holds for `/autopilot`, `/effort`, `/model`, `/read-only`, `/theme` and `/verbosity`. Any other [setting](commands.md#settings), such as Shell, gives way to a skill of its name: `/shell` starts the skill, also in `--print` and in an editor, and the `/` list shows the setting beside it as `/settings > Shell`, which you can choose there or type. A skill whose name breaks the naming rule can't be started this way either. A word after `/` that names no skill is sent as typed with `--print`, and is an unknown command in the session.

A skill with `disable-model-invocation: true` is a command only: Zest leaves it out of the list the model sees and of the skill tool, so only you can start it, and its instructions tell the model to read its files and run its scripts with `bash`, which asks as usual. `/skills` marks it `command only`.

## Symbolic links

- In `~/.agents/skills`, a skill can be a symbolic link to a folder anywhere, such as a clone of a skills repository: `ln -s ~/src/my-skills/write-docs ~/.agents/skills/write-docs`. Zest reads it where the link leads, and shows that folder.
- In the project, a skill, or `.agents` or `.agents/skills` itself, that is a link leading outside the project is skipped with a notice. A link inside the project is followed, except one that leads to the project root, which would make every file in the project part of the skill: it is skipped with a notice.
- Inside a skill's folder, the skill tool follows a link only while it stays inside that folder.

## Adding a skill

There is no command for it: put the skill's folder in one of the two places, and start a session or open one again.

- Copy or `git clone` the folder there, or link it as above.
- [`npx skills add <repository>`](https://github.com/vercel-labs/skills) installs a repository's skills into the project's `.agents/skills/`; with `-g -a codex` it installs them into `~/.agents/skills/`.
- Ask Zest to write one: it writes `SKILL.md` with the `edit` tool, which asks first unless autopilot is on.

Then check it with `zest skills list`, as the model can too: it names what is wrong with the skill, before any session loads it.

`/skills` lists the skills the session found, yours and the project's apart, each with its description, and each notice. Enter puts the selected one in the input as `/<name>`, ready to start; one you can't start yourself has no arrow. With none of your own, it says where to put one.

### A command of your own

Every skill is a command too, so a skill named `standup` gives you `/standup`. Save this as `~/.agents/skills/standup/SKILL.md` to have it in every project, or as `.agents/skills/standup/SKILL.md` in one project, for everyone who works on it:

```markdown
---
name: standup
description: Writes the note for the daily stand-up from your latest commits. Use when the user asks for a stand-up note.
---
Run `git log --all --since=yesterday.midnight --author="$(git config user.email)" --format='%h %ad %s'`.
Sum up what it lists in at most five short lines, in the user's own words: first what is done, then what is still open.
When it lists nothing, say so and ask what to write.
Cover this too, when something stands here: $ARGUMENTS
```

1. **Check it** with `zest skills list`. It lists `standup`, and names on stderr what is wrong with a skill.
2. **Use it:** type `/reload`, then `/standup`, or `/standup the release` with something to add. The commands it has the model run ask as usual.
3. **Take it back:** delete the folder `standup` and type `/reload`.

Without `disable-model-invocation: true` in its front matter, the model may also start it by itself when a task calls for it. Add that line to a command only you should start, such as one that deploys.

## Trust

A project's skills are untrusted content, like its `AGENTS.md`: the model reads them as guidance, and they can steer it, but they can't change what Zest asks you, add to the allowlist or turn on autopilot. Read a project's `.agents/skills/` before you work in a repository you don't trust, as you would its scripts. Skill files go to the model provider like any file the model reads. See [The security model](../security.md).
