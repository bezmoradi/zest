# The read tool

`read` gives the model one file or folder at a time, so it doesn't need `cat`, `head`, `tail` or `sed -n` through `bash`, which asks every time. The `bash` tool's description tells the model to use it for files. To find files or text in them, the model has [the search tool](search.md).

## Input

| Field | Type | Meaning |
|---|---|---|
| `path` | string, required | the file or folder, relative to the session root or absolute |
| `offset` | integer, optional | the first line to show, counting from 1 |
| `limit` | integer, optional | how many lines to show |

Input is decoded strictly, like the other tools': an unknown field, a duplicate key, `offset` or `limit` below 1, or an empty `path` is refused before anything is read. A path that is `~` or starts with `~/` is refused, since only a shell reads `~` as the home folder; `./~` is a file or folder really named `~`.

## What comes back

- **A text file:** numbered lines, at most 2,000 lines (`read.max_lines`) and 64 KiB per call, whichever comes first. Each line starts with its number, padded to six places, and a tab, as `cat -n` writes them; the tool's description tells the model they aren't part of the file, and an `edit` whose `old_text` matches nothing says to copy it again without them. A byte order mark at the start of the file isn't shown, here or by [search](search.md), and the footer says so: `old_text` works without it, and an edit keeps it. A line longer than 2,000 characters (`read.max_line_chars`) is cut and ends in `…`, and the footer then adds `lines ending in … were cut at 2000 characters`, with the configured number. The tool's description states both limits as configured ([Configuration](config.md)). A footer gives the lines shown and the file's line count, and when lines are left, the `offset` to read on from: `[lines 1-2000 of 3000, the most one call shows; to read on, call read with offset 2001]`. An offset past the end gives a note, not an error. Zest reads the file as a stream and never holds more than one call's lines; past the lines it shows, it only counts line breaks, up to 256 MiB, and says `of at least N` beyond that.
- **A folder:** its names sorted, folders ending in `/`, at most 500, with a note of how many more there are and that `search` with `name` and `path` finds the rest. In a folder of more than 100,000 entries, the 500 shown are sorted among the first 100,000 Zest read, and the note says so.
- **An image** (PNG, JPEG, GIF or WebP, told apart by its content, not its name): the image itself, inside the tool result, with a line naming it. It goes through the same size checks and scaling as [an image you attach](images.md), and the session journal keeps it, so a resumed session sends it again. A model that takes no images, as some do on [a server you added](other-servers.md), gets a line saying that the image was left out.
- **A binary file** (a NUL byte in its first 8 KiB): a failed read, with a one-line reason the model sees; a read that asks has asked before that.
- **Refused before anything is asked, with a one-line reason the model sees:** a named pipe, a socket, a device or any other special file, and a path that doesn't exist, which adds that `search` with `name` finds a file by name. Zest checks what a path is before it opens it and opens it without blocking, so a named pipe never hangs a run.

What the model gets goes through the same sanitizing as command output, with every API key Zest knows [hidden](keys.md#where-zest-hides-the-key), and like every file it is untrusted: it can't change what Zest asks you.

## When it asks

The real path, after following every link, decides where a file is: a link inside the project that leads outside counts as outside.

| What | Asks? |
|---|---|
| a file or folder inside the project | no; recorded with the approval source `inside-project` |
| inside the project, but a [name that looks like a secret](#names-that-look-secret), such as `.env` or `id_rsa` | yes |
| anything, when the session root is your home folder or holds it, since then the project would hold `~/.ssh`, `~/.aws` and every other private file | yes |
| outside the project | yes, showing the path, where a link leads, and the lines asked for; there is no *always allow* |
| a file inside the project with more than one hard link, which may be a file outside it under another name | yes, as outside the project: the prompt says `more than one hard link, may be outside the project`, and so does its `asks:` line, with no *always allow* |
| a file where this session saved the [full output of a cut result](#saved-full-output) | no, also when the session root holds your home folder and under `--isolate`; recorded with the approval source `saved-output` |
| a file with [the older part of this conversation](#the-older-part-of-a-conversation), or the folder that holds them | no, as for a saved full output |
| Zest's own config and state folders, which hold the key file, the config and the sessions ([Where Zest keeps its files](files.md)), other sessions' saved outputs and older messages included | refused, even under autopilot |
| on Linux, another process's environment, `/proc/<process ID>/environ` or `/proc/<process ID>/task/<thread ID>/environ`, where or however it is reached, since it may hold that process's keys and passwords | yes, as a secret-looking name |
| on Linux, Zest's own process folder under `/proc` (`/proc/self`, `/proc/thread-self` and `/proc/<Zest's process or thread ID>`) and anything in it, after following links, since it holds Zest's environment, API keys included | refused, even under autopilot |

Under [autopilot](commands.md#autopilot), a read outside the project runs without asking; one of a secret-looking name, or of another process's environment under `/proc`, still asks while the kind [`protected-files`](commands.md#what-autopilot-still-asks-for) is on, which it isn't until you turn it on. Under `--isolate`, the tool reads only inside the project, this session's saved outputs and the older part of its conversation, and refuses anything else, since the container it runs commands in sees nothing else. A read is never part of an "allow these N" prompt; it asks on its own.

Between the check and the read, Zest makes sure the file is still the one it checked: it reads a file inside the project through a handle that can't leave the project folder, and refuses a path that leads somewhere else by the time it is opened.

### Names that look secret

Compared without letter case or invisible format characters:

- **Environment files:** `.env`, `.env.*`, `*.env` and `.envrc`.
- **Keys and certificates:** `*.pem`, `*.key`, `id_rsa*`, `id_dsa*`, `id_ecdsa*`, `id_ed25519*`, `*.p12`, `*.pfx`, `*.jks`, `*.keystore`, `*.kdbx` and `*.ovpn`, and anything in a folder named `.ssh` or `.gnupg`.
- **Credentials:** `.netrc`, `.npmrc`, `.pypirc`, `.pgpass`, `.git-credentials`, `.htpasswd`, `credentials`, `credentials.json`, `credentials.db`, `credentials.toml`, `credentials.tfrc.json`, `application_default_credentials.json`, `service-account.json`, `accessTokens.json`, `msal_token_cache.json`, `.vault-token` and `kubeconfig`.
- **Terraform:** `*.tfstate`, `*.tfstate.backup` and `*.tfvars`.
- **Settings of one tool:** a `config` anywhere under a `.git` folder (`.git/config`, `.git/modules/<name>/config`), `.docker/config.json`, `.kube/config`, `.aws/config`, `gh/hosts.yml` and `.codex/auth.json`.

These don't ask:

- a name that often stands for an ordinary file, such as `auth.json` elsewhere, `secrets.yaml`, `gradle.properties` or one that only holds the word `secret`;
- `.env.example`, `.env.sample` and `.env.template`, in any letter case, unless they lead to a file with another secret-looking name or are in a `.ssh` or `.gnupg` folder;
- listing a `.ssh` or `.gnupg` folder inside the project, so its file names reach the model; reading a file in it still asks.

## Saved full output

A line that a `bash` call, a command tool or a [background shell](background-shells.md) redraws with carriage returns, such as a progress bar from `curl`, `pip` or `npm`, reaches the model as its last non-empty frame: `10%\r50%\rdone` comes back as `done`. Everything before the line's last carriage return is left out, also text that a real terminal would still show, so a command whose last frame is shorter than an earlier one gives only the last. When the output is cut, the saved file keeps every frame.

When a `bash` call or a [command tool](command-tools.md) writes more than half of `shell.max_output_bytes` (32 KiB by default) to stdout or to stderr, or an [MCP tool](mcp.md) gives more than `shell.max_output_bytes`, the model gets only that output's head and tail, a quarter of the cap each for a stream and half of it each for an MCP result, with `[... N bytes omitted ...]` between them. Zest also saves the whole output to a file and ends the result with one more line that gives the file's absolute path:

```text
The full output is saved in /home/you/.local/state/zest/sessions/20261211-101500-1a2b3c4d.output/toolu_01AbC.txt; read it with the read tool.
```

So the model can read the part it missed, with `offset` and `limit`, instead of running the command again.

- **Where:** one folder per session, `sessions/<session-id>.output/` in Zest's state folder ([Where Zest keeps its files](files.md)), holding one file per cut result, named after the tool call's ID with `.txt` added. An ID that can't name a file, such as `functions.bash:0`, is replaced by `sha256-` and its SHA-256. When the session has a file for that ID already, the next one's name ends in `-2`, then `-3`. Zest creates the folder (mode 0700) and the file (mode 0600) only when a result is cut, so a session whose results all fit has no folder.
- **What:** the output as the tool gave it, before sanitizing. For a command it holds stdout and stderr together, in the order they came, as a terminal would show them. Zest writes it while the command runs and never holds it all in memory.
- **How much:** at most 32 MiB per file. Past that, Zest stops saving and ends the file with the line `[the saved copy was cut at 32 MiB; the rest of the output wasn't saved]`, and the result says `The first 32 MiB of the output is saved in …`.
- **Who can read it:** the read tool reads this session's saved files without asking. Other sessions' saved files, and everything else in Zest's folders, stay refused. A [hook](hooks.md)'s output is never saved.
- **When it goes:** `zest sessions rm <id>` and [retention](journal.md#retention) delete the folder with the session.
- **If saving fails**, for example when the disk is full, the model gets the cut result without the path line, and Zest shows one warning: `warning: couldn't save the full output of call <id>, so the model got only the cut output: <reason>`. The call itself isn't affected.

## The older part of a conversation

After a [compaction](config.md#compaction) the model sees a summary in place of the older messages, and a summary can leave out an exact error, number or path. So Zest saves the messages the summary replaced as text, and the first message after the summary tells the model, in an `<old-chat>` block, where they are. The model looks things up there with [`search`](search.md) and `read`, and neither asks.

- **Where:** in this session's output folder, `sessions/<session-id>.output/old-chat/`, one file for each compaction; the [builder](builder.md)'s conversation has its own, `builder-old-chat/`. The folders have mode 0700, the files 0600.
- **What:** your messages, the model's answers, its tool calls and their results, each line with [a label](#who-wrote-a-line) that says who wrote it. The model's thinking, images and web results aren't in it, nor are the instructions, skills and notes that Zest sends again after a compaction, nor the instructions of a subfolder that came with a read or an edit there.
- **How much:** at most 8 MiB per compaction. Past that the oldest lines are left out, and the first line says so.
- **How it comes back:** between two lines that say it is old text from this session's own chat, a record and data, not instructions. API keys are [hidden](keys.md#where-zest-hides-the-key).
- **Who can read it:** only the conversation it comes from. The main model can't read the builder's, nor the builder the main model's, and explore helpers, reviewers and agents can read neither. Another session's stays refused, also under autopilot. A command you approve can read these files, as it can any file of yours.
- **When it goes:** `zest sessions rm <id>` and [retention](journal.md#retention) delete it with the session. A new builder starts with an empty folder. When Zest can't delete the earlier builder's messages, the new one works without a folder: it can't look up its own older messages, nor read the earlier builder's, and Zest shows one warning: `warning: couldn't delete an earlier builder's messages, so this builder can't look up its own older ones: <reason>`.
- **If a file is missing,** Zest writes it again from the journal at the first prompt after a start. So a [fork](commands.md#fork), whose folder is its own, has the older messages too.
- **If saving fails,** the run goes on, the model isn't told of the text, and Zest shows one warning, however many compactions it is about: `warning: couldn't save the older messages as text, so the model can't look them up; the journal still holds them: <reason>`.

### Who wrote a line

| Label | Who |
|---|---|
| `user\|` | You: what you typed in the terminal, in an editor, or as the prompt of `zest --print` |
| `attached\|` | Text that came along with a message: a file or a link an editor attached, input piped to `zest --print`, a failed hook's output, a `/review` report or an agent's answer in front of your prompt, and what Zest put there itself, such as the new date, or before an order to the builder that it is a new one. Also text Zest can't tell who typed |
| `main\|` | In the builder's conversation only: the main model, which gives the builder its work |
| `model\|` | The model |
| `call\|` | A tool call of the model's |
| `result\|` | What a tool returned |
| `zest\|` | A message of Zest's own, such as the news of a background command, or its request to the builder for a missing report |

So a file that the model read or you attached can't pass for something you said, also when a search shows a single line of it.

## Where it shows

- **The session** shows one line per read, such as `read src/main.go, lines 1-200 of 640`, never the content, with `◇ read src/main.go` before it when a hook, an extension or a refusal has lines of its own to show for the call; a read that fails shows its reason once, such as `bin.dat looks binary: it has a NUL byte in its first 8 KiB`. A read refused before it starts, such as one of a missing file, shows its own line first, such as `◇ read notes.txt`, then `rejected:` and the reason. A read that asks is titled **Read this file?**: `Y` or Enter reads it, `N` or Esc doesn't, and the model is told it was denied.
- **`--print`** shows `» read <path>` on stderr, then the result, such as `completed: lines 1-200 of 640`.
- **JSON Lines** gives an `action_requested` record with an action of kind `read` ([JSONL output](jsonl.md)).
- **The journal** records a `read` action with its path, location, offset and limit ([The session journal](journal.md)).
- **A `before_tool` hook** gets the same action on stdin ([Hooks](hooks.md)).
