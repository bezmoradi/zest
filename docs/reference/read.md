# The read tool

`read` gives Claude one file or folder at a time, so it doesn't need `cat`, `head`, `tail` or `sed -n` through `bash`, which asks every time. The `bash` tool's description tells the model to use it for files.

## Input

| Field | Type | Meaning |
|---|---|---|
| `path` | string, required | the file or folder, relative to the session root or absolute |
| `offset` | integer, optional | the first line to show, counting from 1 |
| `limit` | integer, optional | how many lines to show |

Input is decoded strictly, like the other tools': an unknown field, a duplicate key, `offset` or `limit` below 1, or an empty `path` is refused before anything is read.

## What comes back

- **A text file:** numbered lines, at most 2,000 lines and 64 KiB per call, whichever comes first. A line longer than 2,000 characters is cut with `… [line cut at 2000 characters]`. A footer gives the lines shown and the file's line count, and when lines are left, the `offset` to read on from: `[lines 1-2000 of 3000, the most one call shows; to read on, call read with offset 2001]`. An offset past the end gives a note, not an error. Zest reads the file as a stream and never holds more than one call's lines; past the lines it shows, it only counts line breaks, up to 256 MiB, and says `of at least N` beyond that.
- **A folder:** its names sorted, folders ending in `/`, at most 500, with a note of how many more there are.
- **An image** (PNG, JPEG, GIF or WebP, told apart by its content, not its name): the image itself, inside the tool result, with a line naming it. It goes through the same size checks and scaling as [an image you attach](images.md), and the session journal keeps it, so a resumed session sends it again.
- **Refused, with a one-line reason the model sees:** a binary file (a NUL byte in its first 8 KiB), a named pipe, a socket, a device or any other special file, and a path that doesn't exist. Zest checks what a path is before it opens it and opens it without blocking, so a named pipe never hangs a run.

What the model gets goes through the same sanitizing as command output, and like every file it is untrusted: it can't change what Zest asks you.

## When it asks

The real path, after following every link, decides where a file is: a link inside the project that leads outside counts as outside.

| What | Asks? |
|---|---|
| a file or folder inside the project | no; recorded with the approval source `inside-project` |
| inside the project, but a name that looks like a secret: `.env`, `.env.*`, `*.pem`, `*.key`, `id_rsa*`, `.netrc`, `.npmrc`, `.pypirc` | yes |
| anything, when the session root is your home folder or holds it, since then the project would hold `~/.ssh`, `~/.aws` and every other private file | yes |
| outside the project | yes, showing the path, where a link leads, and the lines asked for; there is no *always allow* |
| Zest's own config and state folders, which hold the key file, the config and the sessions ([Where Zest keeps its files](files.md)) | refused, even with `--yes` |

`--yes` approves the reads that ask, as it does every other call. Under `--isolate`, the tool reads only inside the project and refuses anything outside, since the container it runs commands in sees nothing else. A read is never part of an "allow these N" prompt; it asks on its own.

Between the check and the read, Zest makes sure the file is still the one it checked: it reads a file inside the project through a handle that can't leave the project folder, and refuses a path that leads somewhere else by the time it is opened.

## Where it shows

- **The session** shows one line per read, such as `read src/main.go, lines 1-200 of 640`, never the content. A read that asks is titled **Read this file?**: `y` or Enter reads it, `n` or Esc doesn't, and the model is told it was denied.
- **`--print`** shows `» read <path>` on stderr, then the result, such as `completed: lines 1-200 of 640`.
- **JSON Lines** gives an `action_requested` record with an action of kind `read` ([JSONL output](jsonl.md)).
- **The journal** records a `read` action with its path, location, offset and limit ([The session journal](journal.md)).
- **A `before_tool` hook** gets the same action on stdin ([Hooks](hooks.md)).

`--eval-off read`, a hidden flag for evals, leaves the tool out and drops the advice from the `bash` tool's description ([Evals](../evals.md)).
