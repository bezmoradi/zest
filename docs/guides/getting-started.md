# Getting started

This guide assumes Zest is installed and has a key ([Installation](install.md)). Every command, flag and slash command it mentions is listed in [Commands](../reference/commands.md).

## Before you start

- **Commit or stash your work.** [`/undo`](../reference/commands.md#undo) takes back the file changes of the last command or edit, but only in the project's files that git doesn't ignore. Nothing brings back what a command did anywhere else, such as ignored files, files outside the project or a `git push`; for work where that matters, use [`--isolate`](#isolated-commands) or run Zest in a virtual machine.
- **Start Zest in the project folder.** The folder you start in is the session root: commands start there, "inside the project" means under it, and autopilot covers every unprotected file below it. Started in your home folder or above it, that would include files such as `~/.ssh/config` and your shell's startup files, so Zest refuses to turn autopilot on there.

## A first session

```sh
cd ~/projects/my-app
zest
```

`zest "add a --verbose flag"` opens the same session and sends that request at once. The session needs a terminal that can move the cursor and a UTF-8 locale; from a script, or from Emacs' `M-x shell`, use [`--print`](#run-once-with---print).

Type a request and press Enter; Ctrl+J, or `\` at the end of the line followed by Enter, starts a new line, and so does Shift+Enter in a terminal that tells it apart from Enter. The model replies, and asks for commands and edits as it works. Zest shows each one and waits for your answer.

When a new session starts, and again after each compaction, Zest gives the model your own `~/.agents/AGENTS.md` and `~/.agents/AGENTS.local.md`, if you have them, for instructions you want in every project, then the project's instruction files, from the repository's top folder down to the session root. Each folder gives its `AGENTS.md`, or its `CLAUDE.md` when it has no `AGENTS.md`, never both, then its local file right after it: `AGENTS.local.md`, or `CLAUDE.local.md` when it has none. Names are matched exactly (`agents.md` and `claude.md` aren't read, on macOS as on Linux), and other agents' files, such as `GEMINI.md`, aren't read. Zest never reads `~/.claude`. Local files are personal notes, usually git-ignored, and are sent as written: every instruction file, local ones included, goes to the model provider in full. They share a cap of 32 KiB in total, yours counted first; a file that would go past it is skipped with a notice naming it. Your files may be links to files elsewhere in your home folder, and a project's may be a relative link to a file in the session's folder; a link with an absolute target is skipped with a notice that says so. One that has a secret-looking name, such as `.env`, or is in Zest's own folders, by its path or where its link leads, is skipped with a notice. Like every file and command output, they are untrusted: they can't change what Zest asks you.

Folders below the session root can have instruction files too, by the same rules, such as `api/AGENTS.md` in a project with several parts. Zest sends a folder's files the first time work enters it: a `read` of a file in it or of the folder itself, a `search` whose path is in it, or an `edit` of a file in it, once the call has run. They go with that call's result, with those of every folder between the session root and it not sent yet, each file labelled with the folder it applies to. Later calls in the same folder send nothing again. A command doesn't enter a folder, since every command starts in the session root, and a search sends only the files of the folder it was given, not of the folders its matches are in. These files count toward the same 32 KiB cap. After a compaction they're sent again with the top-level ones, and a resumed session remembers which folders it entered, so it neither sends them twice nor loses them. An [explore helper](../reference/explore.md) gets the files of the folders it works in, in its own conversation, under a cap of its own. A [`/review`](../reference/review.md) reviewer or adjudicator gets the top-level files in its first message and the files of the folders it works in, under a cap of its own, but never a local file. `/context` lists every instruction file sent, with its size, and `/status` counts them.

It also lists the [skills](../reference/skills.md) in `~/.agents/skills/` and the project's `.agents/skills/`, by name and description; the model loads one when a task calls for it, without asking, and `/skills` shows what was found.

## Approving commands

A command prompt is titled **Run this command?** and shows the exact command, where it runs, and hints such as `uses the network` or `deletes files`. The hints are incomplete and never decide anything; read the command itself.

| Key | What it does |
|---|---|
| `y` or Enter | run it once |
| `a` | always allow: add it to the allowlist, then run it ([below](#the-allowlist)); offered only for a single simple command, and not for a [command that always asks](../reference/commands.md#commands-that-always-ask), such as `sudo`, `git push` or `zest update` |
| `s`, then Enter | run it, and run the exact same command without asking until the session ends; kept in memory only, offered where `a` is |
| `n` or Esc | don't run it; the model is told it was denied |
| Ctrl+C | stop the run |

**Enter on its own runs the command**, as `y` does: read the command before you press it. A prompt takes an answer only after a 400 ms pause in typing, and a letter answers only when no other follows it within 400 ms, or at once with Enter, so a sentence you are typing, or text you paste, never answers it: it goes to your input, and the prompt shows it as `your text`, as it does text you typed just before the prompt opened. There, Enter sends it to the model as a steer and Esc goes back to the answers; the key line is drawn at full strength from the start all the same. A command longer than the window must be scrolled to its end (↓, PgDn, End) before `y` works.

On a timeout (120 seconds by default) or Ctrl+C, Zest stops the command's process group. On macOS, a process that leaves the group, for example by calling `setsid()`, keeps running; on Linux, Zest stops it too.

Commands run with no terminal and an empty stdin, so nobody could type into an editor they open. Zest sets `GIT_EDITOR` and `GIT_SEQUENCE_EDITOR` to `false` for every command it runs, on your machine and under `--isolate`, replacing yours, so `git commit` without `-m` or `git rebase -i` fails at once with git's own error instead of waiting for the timeout.

## Approving edits

An edit prompt is titled **Apply this edit?** and shows the file, whether it is inside the project, and the diff.

| Key | What it does |
|---|---|
| `y` or Enter | apply this edit |
| `n` or Esc | don't apply it |
| Ctrl+C | stop the run |

Zest writes an edit only if the file still holds exactly what it showed you; if the file changed in between, the edit fails and nothing is written.

## Reading files

The model reads files and folders with the `read` tool. A read inside the project runs without asking and shows one line, such as `read src/main.go, lines 1-200 of 640`. A read outside the project, or of a name that looks like a secret such as `.env`, asks first with a prompt titled **Read this file?**: `y` or Enter reads it, `n` or Esc doesn't. Zest's own config and state folders are never read. [The read tool](../reference/read.md) has the limits and the rules.

It finds files and text in them with the `search` tool, which also runs without asking inside the project and shows one line, such as `search "TODO" under src, 4 matches in 2 files`. A search outside the project asks first with a prompt titled **Search outside the project?**. [The search tool](../reference/search.md) has the details.

## The allowlist

The allowlist is a list of commands in your config file that run without asking. To add one, press `a` at its prompt: Zest offers the exact command as an entry; `p` turns it into a prefix entry and drops one word from the end each time you press it again, never down to a prefix such as `git` that would also cover a [command that always asks](../reference/commands.md#commands-that-always-ask), such as `git push`, or to one that names only a program on [this list](../reference/config.md#programs-p-never-leaves-alone), such as `rm`, `vim`, `scp` or `npx`; `y` adds the entry shown and runs the command, and `n` goes back. `/allowlist-defaults` offers `ls` (any arguments), `pwd` and `git status --porcelain`, and asks before adding them; read the caveat below about `git` first.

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

With autopilot on, commands and edits run without asking, so Zest can keep working while you're away. A short list still asks: deleting outside the project or the project's `.git`, writing a git hook or `.git/config`, an edit of a secret-looking file such as `.env`, git work that throws changes away or pushes them, `sudo`, a write to a dot file in your home folder such as `~/.zshrc`, `~/.ssh` or Zest's own folder, a download piped into a shell or run by an interpreter such as `python3`, a `zest` command that changes Zest's own config or permissions, replaces the zest program, deletes your API key or a session, or signs in or out of an MCP server, an edit or write into Zest's own config or state folders, publishing a package, wiping a disk, a command Zest can't read clearly, the read or search tool reaching a file with a secret-looking name (a command such as `cat .env` isn't checked for that and runs), and anything you add to [`permissions.ask`](../reference/config.md#the-ask-list), which is empty at first. Each such prompt names its reason. [Autopilot](../reference/commands.md#autopilot) has the details.

Everything else runs, edits of build files such as `Makefile`, `package.json` or `.github/workflows/` included. Commit before you turn it on, and use [`--isolate`](../reference/isolation.md) for work you don't trust.

The line under the input shows it: `autopilot off (Shift+Tab to turn on)`, or `autopilot on (Shift+Tab to turn off)` in the warning color; in your home folder, where it can't be turned on, just `autopilot off`. On a narrow window the part in brackets goes first, and then `autopilot off`; `autopilot on` always stays. Turn it on in one of these ways:

- Shift+Tab, or `/autopilot on`: for this session, until Shift+Tab again or `/autopilot off`. A resumed session starts with it off.
- `zest --autopilot`: on from the start, in every session of this invocation.

Neither works when the session root is your home folder or holds it. `/autopilot` alone opens a list of `off` and `on` with the current one selected, and `/status` shows it too. Autopilot checks what a command says, not what the programs it starts do, and `/undo` takes back only the file changes its commands and edits made in the project, so keep your work committed.

## Stopping and quitting

- Ctrl+C during a run stops it: Zest cancels the request or stops the running command. A second Ctrl+C quits at once. Esc never stops a run and never quits.
- Ctrl+C with text in the input clears it, and Up brings it back; on an empty input, press it twice within 2 seconds to quit.
- Ctrl+D on an empty input, or `/exit`, quits.

Changing the window's width clears the terminal's scrollback, also what your shell printed before Zest started, and prints this session again at the new width. Build output you still need belongs in a file or another window.

## Sessions and resuming

Zest saves every session as it goes. In the UI:

- `/sessions` lists this folder's saved sessions, newest first;
- `/resume` lists them to pick one, and `/resume <id>` switches to one;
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

If Zest stopped in the middle of an action, for example after a crash, resuming the session never runs that action again. An action that may or may not have happened is marked *outcome unknown*, and if the model asks for the same action again, Zest asks you even under autopilot. If a command from before the crash is still running, the UI asks whether to wait for it (`w`), terminate it (`t`, offered only when Zest can confirm it is the same process) or carry on (`c`); `--print` names the command and its process group, runs nothing and exits 1.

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

- With a terminal, Zest asks on it: `Allow? [y]es once / [n]o or Enter`. Enter alone means no.
- Without a terminal, as in CI, every call that needs approval is denied, and Zest exits with code 3 after the run. Allowlisted commands still run.
- `--autopilot` runs every call except the few autopilot still asks for, which are denied and make Zest exit with code 3. Never use it on input you don't control, such as issue or pull request text: it is close to running that text as a script, with your key readable.

When anything ran without asking, the run ends with a line that counts it by kind and reason, such as `zest: ran without asking: 3 commands (allowlist), 2 edits (autopilot)`, on stderr in `--print` and at the end of the run in the session. The reasons are the allowlist, autopilot and `--isolate`; reads that never ask, such as loading a skill or reading a file inside the project, aren't counted, while a read outside the project that autopilot ran is.

`--output jsonl` writes the run as JSON Lines on stdout, a stable format for scripts, described in [JSONL output](../reference/jsonl.md). `--resume <id>` and `--continue` work with `--print` too. The exit code says how the run ended; [Commands](../reference/commands.md#exit-codes) lists them.

## Isolated commands

`zest --isolate` runs each `bash` command in a new Docker or Podman container that sees only the project folder and has no network, and runs it without asking. Edits still ask. A command can still change or delete any file in the project, so commit or stash first. [Container isolation](../reference/isolation.md) covers what it needs, the image, and what it doesn't contain.

## More

- `/status` shows the session, folder, model and effort, context, cost and spending limit, tokens, and whether commands and edits ask first.
- `/compact` summarizes the conversation so far to free context, and `/compact <focus>` says what the summary must keep; Zest also compacts automatically, by default at 300,000 input tokens.
- `/retry` sends a request again after its answer was discarded, for example when the run ended at the output limit.
- `/theme` picks the colors and saves them, and `/reload` reads the config file again ([Themes](../reference/themes.md)).
- [The config file](../reference/config.md) sets the model, limits, timeouts, the allowlist and more. `zest config set <key> <value>` changes one key without opening the file, `/settings` lists every setting in the session, and a setting's name typed after `/` opens it directly or takes a value, as in `/model` or `/command-timeout 300` ([Settings](../reference/commands.md#settings)). Some, such as the model, effort and theme, ask whether to keep a change for this session only or save it as the default for new sessions.
