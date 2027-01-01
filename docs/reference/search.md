# The search tool

`search` finds files by name and text inside files under a folder, without running a command, so the model doesn't need `grep`, `rg` or `find` through `bash`, which asks every time. The `bash` tool's description tells the model to use it for that.

## Input

| Field | Type | Meaning |
|---|---|---|
| `pattern` | string, optional | a regular expression in Go's RE2 syntax, which has no lookaround or backreferences, matched against each line of each text file, or [across lines](#a-pattern-across-lines) when it needs a line break; `(?i)` at its start ignores case |
| `name` | string, optional | a file name pattern such as `*.go`, with `*`, `?` and `[...]`, matched against the file's name only, never its folders; it has no `**` or `{a,b}` |
| `path` | string, optional | the folder or file to search, relative to the session root or absolute; the session root when not given |

Give `pattern`, `name` or both. With `name` alone, the result lists the files with that name; with both, only those files are searched for the pattern. Input is decoded strictly: an unknown field, a duplicate key, neither `pattern` nor `name`, a `pattern` that isn't a valid regular expression or that needs `\r\n` ([which never matches](#a-pattern-across-lines)), a `name` that holds a `/`, holds `{` and `,` as in `*.{ts,tsx}` (which would otherwise match nothing), or isn't a valid pattern, or an empty `path` is refused before anything is read, with the reason and what to do instead. A path that is `~` or starts with `~/` is refused, since only a shell reads `~` as the home folder; `./~` is a file or folder really named `~`.

## A pattern across lines

A pattern that can't match without a line break, such as `@setup\n\s*def \w+`, is matched against the whole text of each file. Any other pattern is matched against one line at a time, also one that only could match a line break, such as `foo\s*bar`, `[^"]*`, `(?s)start.*end`, `end\n?` or `foo|a\nb`: it finds only what stands within one line. To search across lines, write a `\n` that has to be there, as in `foo\n\s*bar`.

In a pattern across lines:

- `^` and `$` are the start and end of a line, `\A` and `\z` those of the file.
- `.` doesn't match a line break, unless the pattern says `(?s)`. `\s` and a class such as `[^"]` do.
- A line break is `\n`, also in a file that writes it as `\r\n`, so both kinds of file give the same matches. A pattern that needs `\r\n`, also in only one of its alternatives, is refused with that reason; `(\r\n|\n)` is fine.
- A match starts where the one before it ended or later, so two matches can share a line, which is then shown with each.

Some patterns make Zest read the rest of the file again after each match, such as `end\n(?s:.*never)?`. Zest reads each file once in full, and beyond that a number of characters that is smaller the larger the pattern is: about 18 Mi for this one, a quarter of a Mi for one with `{1000}` in it. Then it gives that file up, keeps the matches it has, and the footer says so: `Not searched: the rest of 1 file, since this pattern reads it over and over, so use a simpler one`. The line on the screen says `without the rest of 1 file`. A pattern with a large repeat can still take minutes in a file of 1 MiB; Ctrl+C stops it.

## What comes back

- **With a pattern:** one line per matching line, `path:line number: text`, such as `src/main.go:12: func main() {`. The whole line is searched, however long. A line longer than 300 characters is shown cut to 300 characters, ending with `…`, and the footer then adds `Lines starting or ending in … were cut to 300 characters`: from its start, or, when the first match ends past that, from about 100 characters before the match, with `…` in front, such as `app.min.js:1: …var a=1;function needle(){`.
- **With a pattern [across lines](#a-pattern-across-lines):** every line of a match, whole: the first as above, and each further one as two spaces, its number and its text. It counts as one match:

  ```text
  src/app.py:12: @setup
    13:     def start(self):
  ```

  A match of more than 10 lines shows its first 10, then a line such as `… 5 more lines, to line 27`, and the footer adds `Matches of more than 10 lines were cut to their first 10`. A line longer than 300 characters is cut as above, a further line always from its start.
- **With a name only:** one path per line.
- **The footer** gives the count, such as `[3 matches in 2 files]` or `[4 files]`, or `[no matches]`.
- **At most 200 results and 64 KiB** come back. A match is shown as a whole or left out. Past that the footer gives the total and says what to narrow: `[the first 200 of 1111 matches, in 1 file; narrow the pattern or the path to see the rest]`.
- **Paths** are relative to the session root for a search inside the project, and absolute outside it. Results come in the order of the folders' names.

Searching skips:

- folders named `.git` in any letter case, such as `.GIT`, and links, which it doesn't follow; a `path` that is a folder inside a `.git` folder, such as `.git/modules`, isn't walked either;
- Zest's own config and state folders, and on Linux Zest's own process folder under `/proc` (`/proc/self`, `/proc/thread-self` and `/proc/<Zest's process or thread ID>`), which holds its environment, API keys included;
- for a pattern, binary files (a NUL byte in their first 8 KiB), files over 1 MiB and files with a secret-looking name (the same names [read](read.md) asks for, such as `.env`, `*.pem` or another process's `/proc/<process ID>/environ`, judged on the whole path, so a search of `~/.ssh` or `~/.aws` itself counts its keys and config), and inside the project files with more than one hard link, which read treats as outside the project, since one may be a file outside it under another name. The footer counts them and says why, such as `Not searched: 1 binary file, 1 file with a secret-looking name, which read asks for` or `Not searched: 1 file with more than one hard link, which read asks for, since it may be a file outside the project under another name`, so the model can read one on purpose, and asking. A `path` that names one such file is searched once the search is approved, since it always asks.

In the folder with [the older part of this conversation](read.md#the-older-part-of-a-conversation), it takes files up to 8 MiB and leaves out nothing for git's sake.

It leaves out the files and folders git ignores, as `ripgrep` does: those that `.gitignore` files list, the ones in the session root, in each folder above it up to the repository's top, in each folder between it and `path`, and in each folder it walks, with git's pattern rules (`*`, `?`, `[...]`, `**` as a whole part or right after a line's literal start, as in `logs**/*.log`, a leading or middle `/` anchoring a pattern to its folder, a trailing `/` for folders only, and `!` to take a file back in), skipping a byte order mark at the start of the file. The footer counts them, such as `Not searched: 2 files or folders git ignores`; an ignored folder counts once when it isn't walked. A `path` that names an ignored folder or file, such as `node_modules/react`, is still searched. In a git repository it also reads the repository's `.git/info/exclude` and your own `~/.config/git/ignore`, or `git/ignore` in `$XDG_CONFIG_HOME`; a `.gitignore` wins over both. When the session root lies in a folder that git ignores, only the `.gitignore` files in the root and below it count, so a search there still finds something. It runs no git for this, and doesn't read a file that `core.excludesFile` names. A file git tracks is searched whatever those files list, as git never ignores one: Zest reads the names from the repository's index, and walks an ignored folder that holds such a file, for those files only. Patterns are matched with letter case, whatever `core.ignorecase` says. It reads several files at once, one per CPU core, and still gives results in the order of the folders' names. It stops after 500,000 files and folders and says so. Ctrl+C stops it at once.

A pattern is matched against each file with every API key Zest knows already replaced by `[Zest's API key, hidden]`, so a search for a key, or a piece of it, finds nothing ([keys.md](keys.md#where-zest-hides-the-key)).

What the model gets goes through the same sanitizing as command output.

## When it asks

It asks as [read](read.md#when-it-asks) does for the folder or file named in `path`:

| What | Asks? |
|---|---|
| a folder or file inside the project | no; recorded with the approval source `inside-project` |
| a folder or file inside the project with a secret-looking name, such as `.env.d` | yes |
| anything, when the session root is your home folder or holds it | yes |
| outside the project | yes, showing the folder, where a link leads, and what it looks for; there is no *always allow* |
| a file inside the project with more than one hard link | yes, as outside the project, saying `more than one hard link, may be outside the project`; there is no *always allow* |
| the folder with [the older part of this conversation](read.md#the-older-part-of-a-conversation), or a file in it | no, also when the session root holds your home folder and under `--isolate`; recorded with the approval source `saved-output` |
| Zest's own config and state folders otherwise, and on Linux Zest's own process folder under `/proc`, after following links | refused, even under autopilot |

Under [autopilot](commands.md#autopilot), a search outside the project runs without asking; one whose path has a secret-looking name, or is another process's environment under `/proc`, still asks while the kind [`protected-files`](commands.md#what-autopilot-still-asks-for) is on, which it isn't until you turn it on. Under `--isolate`, it searches only inside the project and the older part of this conversation. A search is never part of an "allow these N" prompt.

## Where it shows

- **The terminal UI:** one line with what it looked for and what it found, such as `↳ search "beta" in files named *.md under src, 1 match in 1 file`, never the matches themselves. A search that asks shows `Search outside the project?`, or `Search inside the project?` for a secret-looking file or when the session root holds your home folder, with the folder and what it looks for.
- **`--print`:** on stderr, `» search "beta" under src` and, indented by two spaces, `completed: 1 match in 1 file`.
- **JSON Lines and the journal:** the action `kind` `search`, with `path` (the folder or file, absolute), `location`, and `pattern` and `name` when given ([JSON Lines](jsonl.md), [the journal](journal.md)).
- **A [`before_tool` hook](hooks.md)** gets the same action.
