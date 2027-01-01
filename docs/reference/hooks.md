# Hooks

A hook is a command you set in your own config file that Zest runs at a fixed moment of a run. Zest has three moments, or events: `turn_end`, when the model finishes a reply without asking for a tool, after a run that [did something](#when-turn_end-hooks-run), `before_tool`, when a tool call is prepared and before its approval is decided, and `after_tool`, when a tool call has run, such as a formatter after an edit. A hook can send the model back to work, block a tool call, [ask you about one](#a-hook-that-asks) or add to a call's result; it can never allow anything without asking, change a call's input or undo a call. [`/undo`](commands.md#undo) takes back what any hook changes in the project together with the rest of its task, the run for one prompt.

Hooks come only from your config file: `config.toml` in Zest's config folder, or the file `--config` names. Zest never reads hooks from the project, so a repository can't add a hook. A hook you set can still run the project's code: `make check` runs the project's `Makefile`, and its targets run the project's scripts and tests, every time the hook runs and without asking. With autopilot on, the model can change those scripts and tests, and the `Makefile` itself, before the hook runs them, without asking, so a passing check can hide a weakened test; when the run ends, Zest names the files a `turn_end` hook may depend on that the model changed ([below](#when-the-model-changed-what-a-check-reads)). Under [`--isolate`](#under---isolate), hooks run in the container like commands. No hook is set by default. `zest --clean` runs no hook ([`--clean`](commands.md#zest)). No hook runs in [read-only mode](commands.md#read-only-mode) either, since a hook runs a command.

## Setting a hook

```toml
[[hooks]]
event = "turn_end"
command = ["make", "check"]
timeout_seconds = 300

[[hooks]]
event = "before_tool"
command = ["/home/me/.config/zest/scripts/guard"]

[[hooks]]
event = "after_tool"
tools = ["edit"]
command = "gofmt -l . | grep . && exit 1 || exit 0"
parallel = true
```

| Key | Default | Accepted values |
|---|---|---|
| `event` | none: required | `"turn_end"`, `"before_tool"` or `"after_tool"` |
| `command` | none: required | The program and its arguments as an array of strings, such as `["make", "check"]`, which Zest runs without a shell; or one string, such as `"make check"`, which Zest runs as `sh -c "make check"`, and shows that way. The program is looked up on `PATH` or given as a path; a relative path is taken from the session root. [Command tools](command-tools.md) take only the array, since the model fills in their arguments |
| `timeout_seconds` | `60` | A whole number of seconds from 1 to 86400 |
| `tools` | every tool | For `before_tool` and `after_tool` only: the tools the hook runs for, by their exact names as `tool_name` gives them, such as `["search", "read"]` or `["github__create_issue"]`. No patterns; a name no tool has is accepted and never matches ([with a warning](#before-a-hook-runs) when no tool could have it) |
| `parallel` | `false` | `true` runs the hook at the same time as the hooks of the same event next to it in the file that are also marked `parallel = true` |

Hooks of the same event run one after another, in the order of the file, except that hooks marked `parallel = true` that follow each other in the file, among that event's hooks, run as one group at the same time; the next hook starts after the whole group has finished. Their results are shown, journaled and sent to the model in file order, whichever finished first. `/hooks` in the session lists the hooks in force, by event, with the config file's path. A change made in `/hooks` or `/settings` [applies by itself](commands.md#when-a-saved-setting-applies); after one made outside the session, `/reload` or `/new` brings the new hooks, and [a line after the next run](commands.md#when-something-new-waits-for-reload) says so. Each runs in the session root with the environment a `bash` call gets, `AGENT=zest` and `ZEST=1` among it (see [the environment of the commands Zest runs](commands.md#the-environment-of-the-commands-zest-runs)), stdin holding the event as JSON, and stdout and stderr captured, capped at `shell.max_output_bytes` and sanitized as a command's output is. Zest stops a hook still running at its timeout, as it stops a command.

Strict loading refuses, with exit code 2 before anything is sent, a hooks entry with an unknown key, an event Zest doesn't have, a missing or empty command or one whose program, or shell line, is only spaces, a timeout out of range, `tools` on a `turn_end` hook, an empty `tools` list or one that names a tool twice, or a `parallel` that isn't `true` or `false`.

## Adding a hook

This script asks before a command that looks like a commit on `main`. It reads the call with `jq`, which has to be installed:

```sh
#!/bin/sh
command=$(jq -r .tool_input.command) || exit 1
case $command in
*git*commit*) ;;
*) exit 0 ;;
esac
case $command in
*switch*main*commit* | *checkout*main*commit*) ;;
*) [ "$(git branch --show-current)" = main ] || exit 0 ;;
esac
echo "commit to main anyway?"
exit 199
```

`exit 199` [asks you](#a-hook-that-asks). To block the commit without a question, end with `exit 1`; the model then gets the line above it as the reason.

1. **Save it** as `ask-on-main` in the folder `scripts` of [Zest's config folder](../guides/what-to-use.md#where-its-script-goes), such as `/home/me/.config/zest/scripts/ask-on-main`, and make it executable with `chmod +x`.
2. **Try it** by hand, on `main` and on another branch, before you add it, since a `before_tool` hook that can't run or fails blocks every call it covers. On `main` this prints the question and 199, elsewhere 0:

   ```sh
   echo '{"tool_input":{"command":"git commit -m x"}}' | /home/me/.config/zest/scripts/ask-on-main; echo $?
   ```

3. **Add it**, then run `zest config check`, which warns when the hook can't run:

   ```sh
   zest config add hooks '{event = "before_tool", tools = ["bash"], command = ["/home/me/.config/zest/scripts/ask-on-main"]}'
   ```

4. **Use it:** type `/reload`. From then on it runs by itself, in every project.
5. **Take it back:** `zest config remove hooks 1`, with the number `zest config show` gives it, delete the script, and type `/reload`.

**It goes by the words in the command, so it is a reminder and no wall:**

- It also asks about a few other commands, such as `git log --grep commit` or `echo digit; cat commit.txt` on `main`.
- It misses a commit whose command doesn't say so, such as one a script or a git alias makes, and one on `main` in another folder than the one Zest started in.
- It sees only the commands the model runs with `bash`. For your own commits in another terminal, use git's `pre-commit` hook.

**With `--isolate`** it can't reach this script, so [the text goes into the config file](../guides/what-to-use.md#with---isolate). The default image has no `jq`, and the hook would then block every command. Put this line, which needs Perl, in place of the one with `jq`; the default image has Perl:

```sh
command=$(perl -CO -MJSON::PP -e "print decode_json(<>)->{tool_input}{command}") || exit 1
```

## What a hook gets on stdin

One line of JSON and a newline. The field names are those of Claude Code's hook input where the meaning is the same, so a hook script written for Claude Code mostly works.

| Field | Events | Meaning |
|---|---|---|
| `hook_event_name` | all | `turn_end`, `before_tool` or `after_tool`. Claude Code names its events differently (`Stop`, `PreToolUse`, `PostToolUse`) |
| `session_id` | all | the Zest session's ID |
| `cwd` | all | the session root, where the hook runs |
| `tool_name` | `before_tool`, `after_tool` | the tool's name, such as `bash`, `edit`, `read`, `search`, `explore`, `shell_output`, `shell_stop`, `shell_watch`, `skill`, `notes`, `ask_user`, `build`, `build_diff`, `build_message`, `toolbox` for a look through the MCP tools (`list`, `search` or `open`), a [command tool](command-tools.md)'s name, an [extension tool](extensions.md#tool)'s `x_<extension>__<tool>` name or an [MCP tool](mcp.md)'s `<server>__<tool>` name, also for a call made through the toolbox. `tools = ["toolbox"]` picks the looks alone. Claude Code's tool names are capitalized (`Bash`) |
| `tool_use_id` | `before_tool`, `after_tool` | the call's ID |
| `tool_input` | `before_tool`, `after_tool` | the input the model sent, such as `{"command": "npm test"}` for `bash` |
| `action` | `before_tool`, `after_tool` | Zest only: what the call does, as the [journal](journal.md#action-kinds) records it, with a few differences ([below](#the-action)) |
| `extension` | `before_tool` | Zest only, and only for a command an [extension runs through its `exec` door](extensions.md#what-the-doors-give): the extension's name ([below](#an-extensions-command)) |

```json
{"hook_event_name":"before_tool","session_id":"20261211-101500-1a2b3c4d","cwd":"/work/proj","tool_name":"bash","tool_use_id":"toolu_01","tool_input":{"command":"rm -rf build"},"action":{"kind":"command","command":"rm -rf build"}}
```

A `tool_input` holds Zest's own fields, which differ from Claude Code's, so change these names in a script written for it:

| Claude Code | Zest |
|---|---|
| `file_path` (`Read`, `Edit`, `Write`) | `path` (`read`, `edit`) |
| `old_string`, `new_string` | `old_text`, `new_text`; an empty `old_text` creates the file |
| `glob` (`Grep`) | `name` (`search`) |
| `run_in_background` (`Bash`) | `background` (`bash`) |

### The action

`action` has a `kind` and the fields that belong to it, such as `kind` `command` with `command` and `background: true`, `kind` `edit` with `path`, `location` (`inside`, `outside` or `protected`), `old_text` and `new_text`, or `kind` `mcp` with `server`, `name` and `arguments`. The journal page has [the whole table](journal.md#action-kinds). A hook's input differs from it in these:

- `notes` has `text`, the whole new notes.
- `question`, for [`ask_user`](ask-user.md), has `question` and `choices`, each with `text` and, when it has one, `detail`.
- `build` has the task in `task`, not `question`, and `build_message` the correction in `text`.
- `toolbox` has the search's `query` and the `page`, not `pattern` and `offset`.
- `read`, `search`, `edit` and `build_diff` also have `real_path`: where `path` leads once every symbolic link is followed.

A command tool's `command` is its exact argument list as one shell-quoted line. The explore helper's own reads and searches, a [`/review`](review.md) reviewer's calls and an [agent](agent.md)'s go to `before_tool` hooks too, each as its own action; `after_tool` hooks don't run for them. The [builder](builder.md)'s own calls run every hook, each as its own action.

Compare `real_path` in a guard, not `path`, since a link inside the project can lead anywhere: `jq -r .action.real_path`. Two cases need care:

- It's left out when Zest can't follow the path, such as through a link that leads to itself or a folder it may not enter. So refuse a call that has a `path` and no `real_path`.
- The part of it that exists has the letter case and the Unicode form it has on disk, since macOS opens `Secrets` for `SECRETS` too; `path` has the case the model typed, and so does the name of a file an edit would create. So compare names without regard to letter case, such as with `jq -r '.action.real_path | ascii_downcase'`.

To guard files, leave `tools` out: `tools = ["bash"]` covers `bash` and an extension's `exec` door alone, and an edit, a command tool or an MCP tool can change the same file.

An `after_tool` hook gets the same input a `before_tool` hook got for the call, not the call's result: read the files it changed. Claude Code's other fields, such as `transcript_path`, `permission_mode` and `tool_response`, aren't there, and Zest reads nothing a hook prints on stdout as a decision: only the exit status counts. A `before_tool` hook that prints a decision to deny, block or ask as JSON and exits 0 lets the call go on, and a warning says so and how to ask: with [exit code 199](#a-hook-that-asks).

A process a hook leaves running with `&` is stopped when the hook ends, so start a watcher yourself.

### An extension's command

A command an extension runs through its `exec` door reaches the `before_tool` hooks whose `tools` is empty or names `bash`, as a `bash` call:

- `tool_name` is `bash`, and `tool_use_id` the ID of the call the extension's filter or check runs for;
- `tool_input` is `{"command": "<the argv as one shell-quoted line>"}`, with `"cwd": "<the absolute folder>"` added when the command runs in a folder other than the session root, and `"stdin": "<the text>"` when the extension gives the command input, whole but with your API keys hidden. `command` holds the line as it will run, so a key in it isn't hidden, as for a command of the model's;
- `action` is of `kind` `command`.

A hook that fails makes the door answer `denied` with the hook's reason, and the command doesn't run. One that [asks](#a-hook-that-asks) asks you about the command, naming the extension; a no, or nobody to ask, makes the door answer `denied` with the hook's reason. `after_tool` hooks don't run for it, and a change an extension makes through `files.write` goes to no hook.

### Zest inside a hook

A hook runs with `ZEST_HOOK` set to its event, such as `ZEST_HOOK=turn_end`, and a Zest started with that variable leaves out the hooks that could start it again and again, and says which:

| `ZEST_HOOK` | Hooks that don't run |
|---|---|
| `before_tool` | All of them, your guards too, since each of its own calls would start the guard again. Give such a Zest `--read-only`, or don't start one in a guard |
| `turn_end`, `after_tool` or any other value | `turn_end` and `after_tool`. Your `before_tool` guards still run, so a `turn_end` hook that runs `zest --print --autopilot` is as guarded as you are |

The variable also reaches the commands such a Zest runs, so a Zest further down leaves out the same hooks. A hook that clears or changes it, such as with `env -u ZEST_HOOK zest --print`, turns the hooks on again, and only the hook's timeout then ends a Zest that keeps starting itself. Under [`--isolate`](#under---isolate) a hook doesn't get the variable.

## What a hook's result does

A hook that **ran** either passed (exit code 0) or failed (any other exit code), except that a `before_tool` hook with exit code 199 [asks you](#a-hook-that-asks). A hook that **couldn't run** never gave an exit code: its program wasn't found, isn't executable or couldn't start (each says which, and a script whose first line names an interpreter that isn't there, which Windows line ends also cause, or one Zest isn't allowed to run says so), it ran past its timeout, or a signal ended it.

| Event | Passed | Failed (non-zero exit) | Couldn't run |
|---|---|---|---|
| `turn_end` | The next hook runs; after the last, the run ends as usual, unless you sent a message while the hooks ran: the model then gets it and works on | Zest sends the model back to work with a user message that names the hook, counts the tries (`1 of 3`) and holds the hook's result: its exit code, stdout and stderr. Hooks after it don't run this time | A warning to you, and the next hook runs: the model can't fix a missing or hung script, so it isn't sent back. With `--print` the run then fails ([below](#a-check-that-didnt-finish)) |
| `before_tool` | The next hook runs; after the last, the call goes on to the normal approval: the allowlist, autopilot, `--isolate` or a prompt | Exit code 199 [asks you](#a-hook-that-asks). Any other: the call is blocked without asking, even under autopilot: the decision's source is `hook`, and the model gets `Not run (denied)` with the hook's result as the call's result | The same as failed: the call is blocked (fail closed), and the decision says why |
| `after_tool` | The next hook runs | The call has run and its result stands: the model gets the result with the hook's result after it, naming the hook. Hooks after it don't run for this call | A warning to you, `so nothing checked this call's result`, and the next hook runs; the model isn't told, except of a change to [the file it edited](#what-a-hooks-result-does) |

An `after_tool` hook runs only for a call that ran: not for one that was denied, blocked, refused or never started, such as a call to an [MCP server](mcp.md) whose connection broke earlier, which is refused before any hook or approval, nor after a call that a cancelled run stopped. It runs once the call has finished, which for a background command means once it has started, and before the next call of the same reply.

When an `after_tool` hook changes the file the model just edited, as a formatter does, the call's result says so to the model, so it reads the file before its next edit instead of sending text that no longer matches:

```text
edited main.go: replaced 1 occurrence

main.go changed again while the after_tool hooks ran, as a formatter does, so it isn't as you wrote it: read it before you edit it again
```

Zest compares the file with what the edit wrote once the call's hooks have ended, whether they passed, failed, timed out or were cancelled, so a hook that puts the file back as the edit left it adds nothing, and one that removes it is told as such. It does so only for the `edit` tool and its file: a change to another file, or after another tool, isn't told.

When hooks of a `parallel` group fail, each failed hook's result goes to the model, in file order, in one message for `turn_end`, as one blocked result for `before_tool` and after the call's result for `after_tool`; the hooks after the group don't run.

Unlike Claude Code, where only exit code 2 blocks, every non-zero exit code counts as a failure here, but for 199 from a `before_tool` hook.

### A hook that asks

A `before_tool` hook that ends with exit code 199 asks you whether the call may run. What it printed is its reason: its stderr, or its stdout when its stderr is empty, on one line and cut after 500 characters. [Adding a hook](#adding-a-hook) has a complete one, which asks before a commit on `main`.

The approval prompt then has the hook and its reason under the call:

```text
Run this command?
► git commit -m "Fix the build"
⚑ the before_tool hook /home/me/.config/zest/scripts/ask-on-main asks: commit to main anyway?
```

- **It only makes Zest stricter.** The question comes under autopilot too, with `--isolate`, and for a call your allowlist or an earlier *always allow* lets run. A call that `permissions.deny` or another check refuses stays refused, without a question.
- **One question, not two.** When Zest would ask about the call anyway, its prompt holds its own reason and the hook's, with its usual answers. When only the hook asks, the answers are yes and no. A yes lets this one call run and adds no rule, so the hook asks again the next time, also about a call you allowed together with others.
- **Several hooks:** the hooks after one that asks still run. When one of them fails or couldn't run, the call is blocked and nobody is asked; when several ask, one question has every reason.
- **A no** denies the call, and the model gets the hook's reason.
- **Where nobody can answer, the call is blocked** with the hook's reason, for you and the model: with `--print` when there is [no terminal to ask on](commands.md#approvals-with---print), which makes the exit code 3, for the [explore](explore.md) helper and for a [`/review`](review.md). The [builder](builder.md) and an [agent](agent.md) ask you as they do for their other calls, and an editor over [ACP](acp.md#approvals) gets a permission request.
- **For `turn_end` and `after_tool`,** 199 is a failure like any other exit code.

Zest sends the model back at most 3 times for one user message. When a `turn_end` hook fails a fourth time, the run stops with reason `error` and exit code 1, and the message says which hook still failed.

### When `turn_end` hooks run

`turn_end` hooks run when the model finishes its reply and the run did something: a command ran, a file was edited or a tool was used, one that only reads and the provider's own [web search](web.md) included. After a run that only answered, such as one for a question, there is nothing to check, so none runs, and nothing on screen or in the journal names one. A call that never ran, such as one you denied or a `before_tool` hook blocked, doesn't count.

- A turn that tells the model that a [watched background shell](background-shells.md) ended counts as one that did something, since the shell's command did, even when the model only answers: the turn Zest starts for it, and one your own message starts that carries the news. News that the shell still runs and has printed nothing doesn't count.
- `/retry` goes on with the run that stopped, so what that run did still counts, also after you resumed the session.
- In [builder mode](builder.md), the builder's run and the main model's run each go by what they did themselves; the main model's `build` call is a tool call. In the terminal UI, where the main model goes on while the builder works, its `turn_end` hooks don't run until the builder's report has reached it, and an `after_tool` hook of either waits until an edit of the other is written. When the hooks passed as the builder ended its reply and no file changed since, they don't run a second time after the main model's answer. Zest compares [snapshots](commands.md#undo) to tell, so a change only in files that git ignores doesn't count, and without snapshots they run again.

They don't run for a reply that stops for another reason, such as a limit, an error or a cancelled run. A cancelled run stops the hook that is running.

### A check that didn't finish

A `turn_end` hook that couldn't run says nothing about the work. In the session and in an editor you read the warning, and the run ends as finished. A script that calls `zest --print` reads the exit code, so there the run stops with reason `error` and exit code 1, as after a hook that failed a fourth time, and the message names each hook that couldn't run. The model's answer is still printed. Only the last time the hooks ran counts: when another hook sent the model back to work and every hook ran after that, the run ends as they say. While the model still waits for a [watched background shell](background-shells.md), a check that didn't finish is only a warning: Zest goes on waiting, and the hooks run again after the turn the shell's end starts.

```text
zest: run ended: error: the turn_end hook make check couldn't run: timed out after 60 s, the limit in its timeout_seconds, so the run fails: a check that didn't finish hasn't passed
```

## Before a hook runs

The start of Zest, each session opened later, such as with `/new`, and `zest config check` warn about a hook that can't do its job: one whose `tools` name a Zest tool in other capital letters, such as `Bash` for `bash`, or hold something no tool's name can be, such as `Bash|Write`, and one whose program, given as a list, isn't there or isn't executable (`config check` leaves out a path relative to the project, and neither looks inside a container). After the hooks that can't run, one line says how to fix them: `` correct hooks entry 1 in <config file>, or remove it with `zest config remove hooks 1` ``. In read-only mode no hook runs, `before_tool` guards included; a session that starts in it, `/read-only on` and `/hooks` say so.

## Where you see hook runs

- In the session, a hook that passes prints nothing in the default `minimal` view ([`/verbosity`](commands.md#settings)), unless it printed a decision that Zest doesn't read, which gets a warning. A hook still running is named on the working line in every view. A hook that fails, couldn't run or was cancelled, and with `normal` or `verbose` every hook, shows its event, its command and how it ended, such as `passed`, `failed: exit code 1` or `couldn't run: timed out after 60 s, the limit in its timeout_seconds`. A failed hook that printed something adds ` · ` and the first non-empty line of its stderr, or of its stdout when its stderr is empty, such as `failed: exit code 1 · guard: the word forbidden is blocked`; the rest of its output goes to the model. A hook that asked shows `asks:` and its reason. When a `before_tool` hook blocks a call, the line under it reads `✗ denied (hook)`, since the hook's lines above it already say which hook and why. The call's own line always comes first: a read, search, skill, notes, background shell or toolbox call, which otherwise shows one line once it has its result, then starts with a line such as `◇ read notes.txt`. An `after_tool` hook's lines come after the call's own result line, here and with `--print`, though the journal and `--output jsonl` record the hook run before the call's result.
- While a hook runs, the working line above the input names it, such as `running the turn_end hook make check 12s · Ctrl+C to stop`, so a slow hook isn't a silent wait. A command too long for the window wraps onto more rows under the line's text, so the time and `Ctrl+C to stop` still show.
- `--print` prints nothing for a hook that passes either, with the same exception. For any other it writes the same two lines on stderr, starting with `⚑ hook`, the failed hook's first output line included, and the line under a blocking `before_tool` hook reads `denied (hook)`, with no `not run` line after it. A hook that couldn't run at `turn_end` or `after_tool` adds a `zest: warning:` line, for `after_tool` after the hook's lines, so after the call's result.
- `--output jsonl` writes a [`hook_run` record](jsonl.md#hook_run) for each run.
- When the run ends, each of these names the files the model changed that a `turn_end` hook may depend on ([When the model changed what a check reads](#when-the-model-changed-what-a-check-reads)).
- In each of these, a hook given as one string shows as `sh -c '<line>'`, the command Zest runs.
- The session journal records each run in a [`hook_run` record](journal.md#record-types), with the message sent to the model when a `turn_end` hook sent it back, so a resumed session sends the same conversation.

## When the model changed what a check reads

A `turn_end` hook is usually a check, such as `make check`, and a check that passes says only that the files it read pass it. When a run in which a `turn_end` hook ran (passed or failed, not one that couldn't run) ends, Zest names the files the model changed in the task, before the hook last ran, that the check may depend on:

- a file the hook's command names, as a word of the command relative to the session root or an absolute path inside it, such as `scripts/check.sh` in `sh ./scripts/check.sh`, in any letter case and with any invisible format character, as protected paths are compared, since macOS's file system opens `SCRIPTS/Check.sh` for `scripts/check.sh`; an absolute path counts when it reaches the session root through a symlink, such as `/var/...` for a root in `/private/var/...` on macOS, or a link to the project folder;
- a build file, by name in any folder and in any letter case: `Makefile`, `GNUmakefile`, `*.mk`, `justfile`, `.justfile`, `Taskfile.yml`, `Taskfile.yaml`, `package.json`, `pyproject.toml`, `setup.cfg`, `tox.ini`, `pytest.ini`, `noxfile.py`, `conftest.py`, `Cargo.toml`, `pom.xml`, `build.gradle`, `build.gradle.kts`, `CMakeLists.txt` and `Rakefile`, and anything under `.github/workflows/`;
- a test file: `*_test.go`, `test_*.py`, `*_test.py`, `*.test.*` and `*.spec.*` for `js`, `jsx`, `mjs`, `cjs`, `ts`, `tsx`, `mts` and `cts`, and anything in a folder named `test`, `tests` or `__tests__`.

```text
the turn_end hook ran after the model changed files it may depend on: Makefile, pkg/a_test.go, scripts/check.sh
```

The session shows it as a notice after the run's last line, `--print` and `--output jsonl` write it on stderr as a line starting `zest:`, `--output jsonl` also lists the files in the [`run_end` record](jsonl.md#run_end)'s `check_files_changed`, and an editor over [ACP](acp.md) gets it as a `warning` notice. The line names the first 10 files and counts the rest (`and 3 more`); `check_files_changed` holds them all.

Zest can't know what a check really reads, so these are only the likely files: a check can read a file this list misses, such as a fixture or a helper script its `Makefile` calls, and a file named here may not matter to it. Read the changes to them before you trust the result. Zest takes the changed files from the task's [undo snapshots](commands.md#undo), so it names nothing in a session that takes none, for a task whose snapshot failed (the session already says so), or for git-ignored files and files outside the session root, and it doesn't name a file the model changed and then put back as it was.

## Under `--isolate`

With `--isolate`, or `shell.runner = "container"`, each hook runs in a new container, as each command does ([Container isolation](isolation.md)): it sees only the session root, has no network, and gets its stdin through the container client. It gets no `ZEST_HOOK`, which only a Zest reads, and a Zest in the container could reach no model. The program must exist in the image or the project, not only elsewhere on your machine: `its program wasn't found in the container that --isolate runs it in` says that it doesn't.
