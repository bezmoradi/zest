# The user config file

Zest reads one config file, `config.toml` in its config folder (CFG-01; `$ZEST_HOME/config.toml` when `ZEST_HOME` is set). It reads no config from the project: not `.zest/`, `zest.toml`, `.zest.toml`, a project `config.toml` or `.env`. No file means the defaults, an empty allowlist.

Until M5 completes the config (CFG-02), Zest accepts exactly these keys and refuses any other, at any level, with keys compared case-sensitively:

```toml
schema_version = 1

[context]
compact_at_tokens = 150000

[permissions]
allow = [
  ["git", "status", "--porcelain"],
  { prefix = ["ls"] },
]

[ui]
theme = "default"
```

| Key | Meaning |
|---|---|
| `schema_version` | Required, must be `1`. |
| `context.compact_at_tokens` | The input size, in tokens, at which the provider compacts the conversation automatically (CTX-03). A whole number from 50000 to 100000000. Default: 150000, the Anthropic API's own default. |
| `permissions.allow` | The allowlist. Default: empty. |
| `ui.theme` | The theme's name: 1 to 64 lowercase letters, digits and hyphens, starting with a letter or digit. Default: `default`, the built-in theme. |

A bad file, a bad entry or a TOML syntax error stops Zest before any request with exit code 2 and one line on stderr: `zest: config <path>: <problem>`. Approval settings such as `--yes` and `--accept-edits` are never read from the config.

## The allowlist

Each entry is either an **exact** argument vector, `["git", "status", "--porcelain"]`, which matches only that command, or a **prefix**, `{ prefix = ["ls"] }`, which matches the command followed by any more literal words. Every word is a non-empty string with no whitespace, quotes, control characters or any of `` $ ` \ * ? [ ] { } ~ ; | & < > ( ) # ``.

A `bash` call runs without asking only when Zest's shell parser reads it as exactly one simple command: no `;`, `&&`, `||`, `|`, `&`, newline, comment, redirection, variable assignment, subshell, group, `if`, `for`, `case` or function, and every word a single unquoted literal with none of the characters above. Its words must then equal an exact entry, or start with all of a prefix entry's words (whole words; matching is case-sensitive). Anything else asks, and so does a command the parser can't read. A quoted word, such as `touch "a b"`, never matches.

Allowlisted calls also run without a terminal, so a `--print` run whose calls were all allowlisted exits 0. In `--output jsonl` their `decision` has `source: "allowlist"` and the matching entry as `detail`.

At a command's approval prompt, `a` (always allow) offers the exact entry for that command, `p` shortens it to a prefix entry one word at a time, and `y` writes it. `/allowlist-defaults` offers `{ prefix = ["ls"] }`, `["pwd"]` and `["git", "status", "--porcelain"]`. Zest writes the file atomically, keeps its mode (0600 for a new file) and every byte outside the `allow` array, comments included, adds each entry on its own line at the end of the array, and loads the file again before using it.

## The allowlist is a convenience, not a security boundary

An allowlisted command runs with your permissions and no review. Known traps (PRM-04):

- `git` commands can run programs set in the repository's `.git/config`, such as `core.fsmonitor`, `core.pager` and `diff.external`; `git status` runs `core.fsmonitor`.
- `find -exec` and `rg --pre` run commands.
- A project's own scripts and test runners (`go test`, `make`, `npm test`) run project code.
- `git log --output=<file>` and `git diff --output=<file>` write any file you can write, and `--ext-diff` runs a configured program, all with literal words.
- With accepted edits on, the model can write the files that allowlisted commands then run. Protected paths (`.git`, `Makefile`, `GNUmakefile`, `package.json`, `.github/workflows/` and others) always ask, which closes this for those files only. Zest's own config and state folders, which hold this file, always ask too, even when they are inside the project, so an accepted edit can't add allowlist entries.
- With the session root at your home folder or above it, accepted edits cover every unprotected file under it, such as `~/.gitconfig`, `~/.ssh/config` and shell startup files. Start Zest in the project folder.

The hints an approval prompt shows (`uses the network`, `deletes files`, `writes outside the project`, `runs project code`) come from the same parser, are incomplete, and never decide anything.

## Compaction

Every request asks the Anthropic API to compact the conversation once its input reaches `context.compact_at_tokens`: the API replaces the older turns with a summary it writes, and Zest keeps the summary block in the journal and sends it back unchanged. In the interactive session, `/compact` asks for a summary at once. A compaction that comes back without a summary changes nothing: an automatic one stops the run as `context_limit` (exit code 5), says that the compaction failed and offers a new session.

Both are beta features of the API. When an endpoint, such as a gateway behind `ANTHROPIC_BASE_URL`, answers HTTP 400 because it doesn't accept the compaction request, Zest sends that request once more without it, stops asking for compaction for the rest of the process, and says so when the conversation reaches the context limit.
