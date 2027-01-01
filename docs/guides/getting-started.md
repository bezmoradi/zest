# Getting started

This guide assumes Zest is installed and has a key or a sign-in ([Installation](install.md)). Every command, flag and slash command it mentions is listed in [Commands](../reference/commands.md). For something it doesn't cover, see [What to use when](what-to-use.md), and when something fails, [Troubleshooting](troubleshooting.md).

## Before you start

- **Commit or stash your work.** [`/undo`](../reference/commands.md#undo) takes back the file changes of your last task, but only in the project's files that git doesn't ignore. Nothing brings back what a command did anywhere else, such as ignored files, files outside the project or a `git push`; for work where that matters, use [`--isolate`](#isolated-commands) or run Zest in a virtual machine.
- **Know what it costs.** Every request costs money or uses up your plan, and there is no spending limit until you set one: [What it costs](providers.md#what-it-costs).
- **Start Zest in the project folder.** The folder you start in is the session root: commands start there, "inside the project" means under it, and autopilot covers every unprotected file below it. Started in your home folder or above it, that would include files such as `~/.ssh/config` and your shell's startup files, so Zest refuses to turn autopilot on there, unless you turned off the kind `delete-outside`.

## Your first task

One small change, from start to finish, in a project that uses git. The sections below explain each part.

1. **Save your own work.** In your shell, in the project folder:

   ```sh
   git status
   ```

   When it lists changes, commit them, or set them aside with `git stash -u`. Then everything that `git diff` shows later is Zest's.
2. **Look first.** Start Zest so that it can change nothing:

   ```sh
   zest --read-only
   ```

   Ask something you can check, such as `how is this project laid out, and how do I run its tests?`. In this mode Zest itself refuses every command and edit, whatever the model tries.
3. **Ask for one small change.** Type `/read-only off` and answer `Y`. Then say what you want and how you will know it's done, such as `the --help text misspells "directory"; correct it and change nothing else`. Read the diff at the prompt: `Y` applies it, `N` doesn't. To correct the model while it works, type and press Enter.
4. **Run the tests.** Ask `run the tests`. The prompt shows the exact command, and `Y` runs it. They run your project's code as you. When one fails, ask for the fix, and run them again.
5. **Have the change reviewed.** Type `/review`. It tries to break the change and shows a numbered report, for the price of a few more requests. Its commands run without asking, so for code you don't trust read [what that means](../reference/review.md#commands-run-without-asking) first. It fixes nothing by itself: ask for what you want, such as `fix 1`.
6. **Look at the change yourself.** `/diff` shows what the task changed, line by line. Not what you wanted? `/undo` shows what taking back the last task would do, and `/undo yes` does it. A task is one prompt, so after several, type it again for the one before. [Some things it can't take back](../reference/commands.md#limits-of-undo).
7. **Commit.** Do it in your shell, or ask Zest to: `commit this`. The commit asks first, and `git push` always does. If you stashed work in step 1, `git stash pop` brings it back.

Stuck, or curious? Type `/zest` and a question, such as `/zest why did you ask before running that?`. `/zest` alone leads you through these steps.

## A first session

```sh
cd ~/projects/my-app && zest
```

`zest "add a --verbose flag"` opens the same session and sends that request at once. The session needs a terminal that can move the cursor and a UTF-8 locale; from a script, or from Emacs' `M-x shell`, use [`--print`](#run-once-with---print).

Type a request and press Enter; Ctrl+J, or `\` at the end of the line followed by Enter, starts a new line, and so does Shift+Enter in a terminal that tells it apart from Enter. The model replies, and asks for commands and edits as it works. Zest shows each one and waits for your answer.

Zest reads your `~/.agents/AGENTS.md`, then `AGENTS.md` or `CLAUDE.md` from the repository's top folder down to yours, 32 KiB in all unless `instructions.max_bytes` says otherwise, and sends them to the provider. `/context` lists them, and [Instruction files](../reference/files.md#instruction-files) has the rules.

It also tells the model about the [skills](../reference/skills.md) in `~/.agents/skills/` and the project's `.agents/skills/`, by name and description; the model loads one when a task calls for it, without asking, and `/skills` shows what was found.

## Approving commands

A command prompt is titled **Run this command?** and shows the exact command, where it runs, and hints such as `uses the network` or `deletes files`. The hints are incomplete and never decide anything; read the command itself.

| Key | What it does |
|---|---|
| `Y` or Enter | run it once |
| `A` | always allow: add it to the allowlist, then run it ([below](#the-allowlist)); offered only for a single simple command, and not for a [command that always asks](../reference/commands.md#commands-that-always-ask), such as `sudo`, `git push` or `zest update` |
| `S`, then Enter | run it, and run the exact same command without asking until the session ends; kept in memory only, offered where `A` is |
| `N` or Esc | don't run it; the model is told it was denied |
| Ctrl+C | stop the run |

**Enter on its own runs the command**, as `Y` does: read the command before you press it. A command longer than the window must be scrolled to its end (↓, PgDn, End) before `Y` works.

A prompt takes an answer only after a 400 ms pause in typing, so a sentence you are typing, or text you paste, never answers it. The text goes to your input and the prompt shows it as `your text`: Enter sends it to the model, and Esc goes back to the answers.

On a timeout (120 seconds by default) or Ctrl+C, Zest stops the command's process group. On macOS, a process that leaves the group, for example by calling `setsid()`, keeps running; on Linux, Zest stops it too, but only once no background command is running.

Commands run with no terminal and an empty stdin, so nobody could type into an editor they open. Zest sets `GIT_EDITOR` and `GIT_SEQUENCE_EDITOR` to `false` for every command it runs, on your machine and under `--isolate`, replacing yours, so `git commit` without `-m` or `git rebase -i` fails at once with git's own error instead of waiting for the timeout.

## Approving edits

An edit prompt is titled **Apply this edit?** and shows the file, whether it is inside the project, and the diff.

| Key | What it does |
|---|---|
| `Y` or Enter | apply this edit |
| `N` or Esc | don't apply it |
| Ctrl+C | stop the run |

Zest writes an edit only if the file still holds exactly what it showed you; if the file changed in between, the edit fails and nothing is written.

## Reading files

The model reads files and folders with the `read` tool. A read inside the project runs without asking and shows one line, such as `read src/main.go, lines 1-200 of 640`. A read outside the project, or of a name that looks like a secret such as `.env`, asks first with a prompt titled **Read this file?**: `Y` or Enter reads it, `N` or Esc doesn't. Zest's own config and state folders are never read. [The read tool](../reference/read.md) has the limits and the rules.

It finds files and text in them with the `search` tool, which also runs without asking inside the project and shows one line, such as `search "TODO" under src, 4 matches in 2 files`. A search outside the project asks first with a prompt titled **Search outside the project?**. [The search tool](../reference/search.md) has the details.

## The allowlist

The allowlist is a list of commands in your config file that run without asking. To add one, press `A` at its prompt: Zest offers the exact command as an entry, such as `npm test`; `P` turns it into a prefix entry, such as `npm test *`, and drops one word from the end each time you press it again, never down to a prefix such as `git` that would also cover a [command that always asks](../reference/commands.md#commands-that-always-ask), such as `git push`, or to one that names only a program on [this list](../reference/config.md#programs-p-never-leaves-alone), such as `rm`, `vim`, `scp` or `npx`; `Y` adds the entry shown and runs the command, and `N` goes back. The panel of `/permissions` adds and removes entries too, at any time. Zest mentions it once, after you answer the first prompt for `ls`, `pwd` or `git status --porcelain`.

You can also edit the file by hand (`zest config path` shows where it is):

```toml
schema_version = 1

[permissions]
allow = [
  { prefix = ["ls"] },
  ["git", "status", "--porcelain"],
]
```

An exact entry matches only that command; a prefix entry matches the command followed by any more words. Only a single simple command can match: anything with `;`, `&&`, `|`, a redirection, a variable, a quote or a glob always asks.

**The allowlist is a convenience, not a security boundary.** An allowlisted command runs with your permissions and no review, and many commands run code the project controls: `git` runs programs named in `.git/config` (`git status` included), which is why an allowlisted `git` command [asks first](../reference/config.md#allowlisted-git-commands) when the repository's config holds anything but a few harmless keys, `find -exec` and `rg --pre` run commands, and `make`, `go test` or `npm test` run project code. `zest config check` warns about entries like these, but its list is incomplete. [The allowlist](../reference/config.md#the-allowlist) has the matching rules and the known traps.

## The deny list

The deny list works the other way: a command on it never runs, whatever else would let it, autopilot, `--isolate`, the allowlist or your answer, and Zest doesn't ask. Add entries by hand, written like the allowlist's:

```toml
[permissions]
deny = [
  { prefix = ["git", "push"] },
  ["rm", "-rf", "/"],
]
```

A call is refused when any command in it matches, also inside a pipeline, a `&&` list or `$(...)`, behind a wrapper such as `sudo` or `env`, written as a path such as `/usr/bin/git`, or inside a `bash -c` string, and the model is told your rule refused it. **It is a safety net, not a security boundary:** a script, a `git` alias or `$GIT push` gets past it. [The deny list](../reference/config.md#the-deny-list) has the rules and what it misses.

## Autopilot

With autopilot on, commands and edits run without asking, so Zest can keep working while you're away. It still asks about six kinds of action: deleting outside the project, `sudo`, `git push` and publishing, changes in the cloud, wiping a disk and changing Zest's own rules. Nine more are off until you turn them on, such as throwing away git work, so `git reset --hard` runs ([all 15](../reference/commands.md#what-autopilot-still-asks-for)). Choose them in `/permissions`, or press `D` at a question to stop that kind. Add commands of your own to [`permissions.ask`](../reference/config.md#the-ask-list). Each prompt names its reason, and Zest tells you when [these rules changed](../reference/commands.md#when-your-permission-rules-changed) since you last used it.

Everything else runs, edits of build files such as `Makefile`, `package.json` or `.github/workflows/` included. Commit before you turn it on, and use [`--isolate`](../reference/isolation.md) for work you don't trust.

A line at the start says whether it is on, and while it is on, the line above the input says `autopilot on`, or `autopilot on, no limits` once you turned every kind off and have no ask or deny rule. Turn it on in one of these ways:

- Shift+Tab, or `/autopilot on`: for this session, until Shift+Tab again or `/autopilot off`. A resumed session starts with it off.
- `zest --autopilot`: on from the start, in every session of this invocation.

Neither works when the session root is your home folder or holds it, unless you turned off the kind `delete-outside`. Autopilot checks what a command says, not what the programs it starts do, and `/undo` takes back only the file changes made in the project, so keep your work committed.

## Stopping and exiting

- Ctrl+C during a run stops it: Zest cancels the request or stops the running command. A second Ctrl+C exits at once. Esc never stops a run and never exits.
- Ctrl+C with text in the input clears it, and Up brings it back; on an empty input, press it twice within 2 seconds to exit.
- Ctrl+D on an empty input, or `/exit`, exits.

Changing the window's width clears the terminal's scrollback, also what your shell printed before Zest started, and prints this session again at the new width. Build output you still need belongs in a file or another window.

## Sessions and resuming

Zest saves every session as it goes. In the UI:

- `/sessions` lists this folder's saved sessions, newest first; type to narrow the list, and Enter switches to the selected one;
- `/new` starts a new session in the same folder;
- `/clear` clears the screen and keeps the session.

From the shell:

```sh
zest --continue
zest --resume 20261210-174347-66250a58
zest sessions list
zest sessions rm 20261210-174347-66250a58
```

`--continue` resumes the latest session for the current folder; `--resume <id>` resumes any session, and its commands run in the folder it was created in. `/model <id>` switches the model from the next request in the same session and, unless you choose `this session only`, saves it as the default for new sessions, and a resumed session continues with the model it last used; `--model` when you resume switches it the same way, while `model.id` in the config file doesn't. Only one Zest process can use a session at a time.

If Zest stopped in the middle of an action, for example after a crash, resuming the session never runs that action again. An action that may or may not have happened is marked *outcome unknown*, and if the model asks for the same action again, Zest asks you; under autopilot it runs it and says so, unless you turned on the kind `repeats`. If a command from before the crash is still running, the UI asks whether to wait for it (`W`), terminate it (`T`, offered only when Zest can confirm it is the same process) or carry on (`C`); `--print` names the command and its process group, runs nothing and exits 1.

## Run once with `--print`

`--print` (`-p`) runs one request without the full-screen UI, prints the model's final answer on stdout, and prints each action and its result on stderr:

```sh
zest --print "list the TODO comments in this project"
git diff | zest --print "write a commit message for this diff"
```

The request comes from the arguments, or from standard input when there are none (up to 1 MiB). With both, as in the second example, Zest sends the arguments, a blank line and what came on standard input. Zest waits up to 3 seconds for piped input to start; when none comes, it says so on stderr and sends the arguments alone, so pass `</dev/null` from a script that has nothing to pipe in to skip that wait. When it adds piped input, it says how much on stderr, such as `zest: added 45 bytes from stdin to the prompt`.

In a loop that reads a list, give Zest its own standard input; otherwise the first run takes the rest of the list as piped input and the loop ends after one file:

```sh
while read -r file; do
  zest --print "summarize $file" </dev/null
done < files.txt
```

Approvals in `--print`:

- With a terminal, Zest asks on it: `Allow? [Y]es once / [S]ame command for this run / [A]lways / [N]o or Enter:`. `S` also runs the exact same command without asking until this run ends, and `A` adds it to your allowlist, for every later run too. A call that can't be allowed for longer, such as an edit, offers only `Y` and `N`. Enter alone means no ([every answer](../reference/commands.md#at-a---print-prompt)).
- Without a terminal, as in CI, every call that needs approval is denied, and Zest exits with code 3 after the run. Allowlisted commands still run.
- `--autopilot` runs every call except the few autopilot still asks for, which are denied and make Zest exit with code 3. Never use it on input you don't control, such as issue or pull request text: it is close to running that text as a script, with your key readable.

When anything ran without asking, the run ends with a line that counts it by kind and reason, such as `zest: ran without asking: 3 commands (allowlist), 2 edits (autopilot)`, on stderr in `--print` and at the end of the run in the session. With `--output jsonl` the line is left out, and each such call has a `decision` record with its `source` instead. The reasons are the allowlist, a command you allowed for the session (`session grant`), autopilot, `--isolate`, `/review` and `an extension with no asking door`; reads that never ask, such as loading a skill or reading a file inside the project, aren't counted, while a read outside the project that autopilot ran is.

`--output jsonl` writes the run as JSON Lines on stdout, a stable format for scripts, described in [JSONL output](../reference/jsonl.md). `--resume <id>` and `--continue` work with `--print` too. [Zest in a pipeline](pipeline.md) covers CI. The exit code says how the run ended; [Commands](../reference/commands.md#exit-codes) lists them.

## Isolated commands

`zest --isolate` runs each `bash` command in a new Docker or Podman container that sees only the project folder and has no network, and runs it without asking. Edits still ask. A command can still change or delete any file in the project, so commit or stash first. [Container isolation](../reference/isolation.md) covers what it needs, the image, and what it doesn't contain.

## More

- `/help` lists the commands and keys; Enter puts the selected command in the input. And `/zest <question>` answers a question about Zest from [its own guide](../reference/skills.md#the-built-in-skill).
- `/review` has a reviewer try to break your change ([`/review`](../reference/review.md)), and `/agent <name> <task>` runs an agent you wrote ([Agents](../reference/agent.md)).
- `/fork` goes back to one of your earlier prompts, in a new session ([Fork](../reference/commands.md#fork)).
- `/status` shows the session, folder, model and effort, context, cost and spending limit, tokens, and whether commands and edits ask first.
- `/compact` summarizes the conversation so far to free context, and `/compact <focus>` says what the summary must keep; Zest also compacts automatically, by default at 300,000 input tokens.
- `/retry` sends a request again after its answer was discarded, for example when the run ended at the output limit.
- `/theme` picks the colors, the marks, the look of texts and what stands where, and saves the choice, and `/reload` reads the config file again ([Themes](../reference/themes.md)).
- [The config file](../reference/config.md) sets the model, limits, timeouts, the allowlist and more. `zest config set <key> <value>` changes one key without opening the file, `/settings` lists every setting in the session, and a setting's name typed after `/` opens it directly or takes a value, as in `/model` or `/command-timeout 300` ([Settings](../reference/commands.md#settings)). Some, such as the model, effort and theme, ask whether to keep a change for this session only or save it as the default for new sessions.
