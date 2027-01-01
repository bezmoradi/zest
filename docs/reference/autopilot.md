# What autopilot asks about

[Autopilot](commands.md#autopilot) runs every command, edit and [MCP](mcp.md) call without a prompt, except those of the [kinds you chose](commands.md#what-autopilot-still-asks-for). That section has the kinds, how to turn autopilot on, and what it doesn't recognize. This page has the details: look here when a command asked or ran and you want to know why. Each section names its kind, and what it says asks does so only while autopilot and that kind are on.

To run a command without asking although it is on the list, put it on [the allowlist](config.md#the-allowlist), or turn its [built-in rule](commands.md#built-in-rules-on-and-off), such as `git push *`, off in `/permissions`. To be asked for more, use [the ask list](config.md#the-ask-list).

## Deleting outside the project

Kind: `delete-outside`, on until you turn it off.

These count as deleting: `rm`, `rmdir`, `unlink`, `shred -u`, `srm`, `trash`, `trash-put`, `rmtrash`, `gio trash`, `gio remove`, a `find` with `-delete` or one whose `-exec` or `-execdir` runs any of these, an `fd` whose `-x` or `-X` does, the source of `mv` and `gio move`, the sources of `rsync --remove-source-files`, the files that [an archiver](#archivers-that-delete-what-they-pack) packs and deletes, as `tar --remove-files`, `zip -m`, `7z a -sdel` and `rar m` do, the file that [a compressor](#compressors) such as `gzip` or `zstd --rm` removes once it has packed or unpacked it, and the destination of `rsync --delete`. For a `mv`, the prompt says that it moves the path: `autopilot asks: it moves a path Zest can't read: "$f"`.

| Asks | Runs |
|---|---|
| A path that starts with `/` or `~`, outside the project, `/tmp` and, on a Mac, [your own temporary folder](#your-temporary-folder-on-a-mac): `rm -rf ~/old` | A path in one of these two folders, or in the project unless one of the next three sections says otherwise: `rm -rf /tmp/x`, `rm -rf web/cache` |
| A path with `..`, or a relative path after a `cd` that still holds there | A path after a `cd` that has ended, as in `(cd web && npm run build) && rm -rf web/cache`, and one after [a single `cd` that is certain](#a-relative-path-after-one-certain-cd) |
| A path Zest can't read, such as `$X` | [The command's own temporary file](#a-commands-own-temporary-files), and on a Mac [`$TMPDIR/x`](#your-temporary-folder-on-a-mac) |
| `gzip ~/old.log`, `gunzip ~/data.gz` and `zstd --rm ~/old.log`, which remove the file they are given | `gzip -k ~/old.log`, `zstd ~/old.log` and `gzip -c ~/old.log > old.gz`, which keep it |
| `rm -rf link/x`, when `link` leads outside the project | `rm link`, which deletes only the link |
| A path deeper in a folder that may be [a link the same command makes](#links-the-same-command-makes): `ln -s ~/old l && rm -rf l/x` | `rm l`, which deletes only the link |
| A deleting `find` with `-L` or `-follow`, and one with `-files0-from` that deletes or runs something | A `find` without them whose starting paths are in the project |
| Paths `xargs` reads from its input, also in `xargs -I% sh -c 'rm %'`, and the names that `zip -m -@`, `tar --remove-files -T`, `7z a -sdel a.7z @list`, `rar m a.rar @list`, `xz --files` or `zstd --rm --filelist` reads from its input or a list | [A list `find` hands straight to `mv`](#moving-files-a-find-lists) |

- A path is judged where it leads, after Zest follows the links in the folders above it. A path that ends in `/` is followed itself too.
- Each path a pattern such as `app/*/x` matches is judged as if it were written out.
- A `find` is judged by the paths it starts at, also after options such as `-E`, `-x` or `-f`. With `-H`, a start that is a link is judged where it leads. A `find` inside another one's `-exec` is judged at each folder the outer one finds.
- A path that a `find` builds, such as `{}/out/x`, is judged at each match, also in a shell string (`sh -c 'rm "{}"/out/x'`). So `find . -name app -exec rm {}/out/x \;` asks when `app/out` leads outside the project.
- An `fd`, or `fdfind`, that runs a command with `-x`, `-X`, `--exec` or `--exec-batch` is judged as such a `find`, in every section on this page, by the folders it searches and the tests Zest can read, and so is the path `fd` adds at the end when the command has no placeholder.
  - Hidden files count only with `-H` or `-u`. Files git ignores always count, though `fd` skips them without `-I`, so `fd -x rm` asks when it could reach one.
  - A delete of a path made from `{.}`, `{/}`, `{//}` or `{/.}` asks, since Zest can't read it. `fd -e txt -x mv {} {.}.md` runs.
  - Zest asks before a command that deletes or writes when it can't tell what `fd` finds: with a folder it can't read (`fd . "$D" -x rm`), an option it doesn't know, or a pattern without quotes that the shell expands (`fd .* -x rm`). The prompt says `it deletes files that fd finds, and Zest can't tell which` (kind `delete-outside`), or `it changes files that fd finds, and Zest can't tell which` (kind `git-hooks`). A command that only reads runs.
- A `cd` inside `(…)`, `$(…)`, a stage of a pipeline or a background command ends with it.
- An option that changes the folder counts as a `cd` for that one command: `env -C`, `uv --directory`, `poetry -C`, `pnpm -C`, `unshare --wd` and `--root`, `nsenter --wd` and `--root`, `systemd-run --working-directory` and `--root-directory`, `git -C` for `git config --file`, and `find -execdir`. So does the folder after `chroot`. That holds for writes to your settings too.

### Moving files a find lists

`find notes -name '*.md' | xargs -I{} mv {} docs/` and `find notes -name '*.md' -print0 | xargs -0 mv -t docs/` run when all of this holds. Zest looks through the folders the `find` starts at to check it.

- Those folders and the target are in the project.
- Nothing the command moves is ignored by git, not even in a folder that can be rebuilt, such as `dist`; belongs to a `.git` folder; or takes the place of an ignored file. Ignored files count only while `no-undo` is on, and `.git` only while `git-hooks` is.
- Only `sort`, `uniq`, `head`, `tail` or a `grep` that drops lines stands between the two. What they drop still counts.

It asks when the `find` follows links, prints something else (`-printf`, `-exec`) or has a word Zest can't read, other than a test's value in double quotes, such as `-name "$X"`; when the target is a file that exists or is built from the name (`{}.bak`); after a `cd`; and when `xargs` would split a name at a space, a quote or a line break.

### A relative path after one certain cd

`cd /abs/project/web && mkdir .probe && … && rm -rf .probe` is judged as if the path were written in full. That holds when:

- the command starts with that `cd`, to a folder of the project that exists, written out from `/`, with or without one `/` at its end, and `&&` joins everything after it, so nothing runs when the `cd` fails;
- the whole command has no other `cd`, `pushd`, `popd`, `eval`, `source`, `alias` or the like, not even in a text;
- the path has no pattern and no `..`, and the delete stands in the command itself, not behind `xargs`, `env` or `sh -c`.

The delete may also be the text of the command's only `trap`, for `EXIT` alone and joined with `&&` as well: `cd /abs/project/web && trap 'rm -rf .out' EXIT && mkdir .out && …`. Any other relative path after a `cd` asks: `it deletes a relative path after changing folder: .probe`.

### Links the same command makes

A delete or a move is judged as if every link the command makes, copies or moves were already there, wherever that stands: in a later line, a loop, a function, a wrapper or a shell string. A `mkdir` or a delete before it proves nothing. The entry itself, such as `rm -rf /tmp/x`, runs, since `rm` doesn't follow the last name unless the path ends in `/`. A path deeper in it asks when a folder on the way may be such a link:

| Asks | Runs |
|---|---|
| `rm -rf /tmp/l/x; ln -s ~/old /tmp/l`, and `ln -s ~/old web; rm -rf web/old/x`, which counts at both places the link may get | `ln -s ~/old /tmp/l; rm -rf /tmp/k/x` |
| `ln -s ~/old "$X"; rm -rf web/x`: a link at a place Zest can't read counts in every folder below the project's own and below a temporary one | `ln -s ~/old "$X"; rm -rf web` |
| `ln -s "$X" l; rm -rf l/x`: a link to a place Zest can't read, also when a pattern names it | `ln -s "$X" l; rm l` |
| `cp -R vendor /tmp/v; rm -rf /tmp/v/l/x`, when `vendor/l` is a link, also with `-H` or `-P`, unless `-L` comes after it | `cp -R vendor /tmp/v; rm -rf /tmp/v`; `cp -RL vendor web/v; rm -rf web/v/l/x`, since `-L` copies what a link leads to |
| A path deeper in what the command put into a temporary folder with `git clone`, `git worktree`, `git checkout-index --prefix`, `rsync`, `tar`, `unzip` or a copied folder, since it may hold any link: `git clone … /tmp/w; rm -rf /tmp/w/docs/old` | `git clone … /tmp/w; rm -rf /tmp/w/.git`; the same in the project, where **Zest doesn't look into an archive or a checkout** |
| Any path deeper in a temporary folder, beside a git command that works there and may change files, such as `git -C /tmp/w checkout main; rm -rf /tmp/w/a/b`, `pull`, `reset` or `stash pop`; in the project, the same git command makes a folder copied from it count as one that may hold a link | The same beside `add`, `blame`, `branch`, `cat-file`, `check-ignore`, `commit`, `describe`, `diff`, `fetch`, `for-each-ref`, `grep`, `init`, `log`, `ls-files`, `ls-remote`, `ls-tree`, `merge-base`, `push`, `remote`, `rev-list`, `rev-parse`, `shortlog`, `show`, `show-ref`, `status`, `tag` or `git --version` |

Zest doesn't see a link that a program or a script of yours makes, such as `npm install` or `./setup.sh`, nor one that `hg`, `svn` or `patch` puts there, nor one made after it looked.

### Your temporary folder on a Mac

macOS gives each user a temporary folder of their own, `/var/folders/<x>/<y>/T`, and names it in `$TMPDIR`. Autopilot treats it as `/tmp`: a command may delete or move what is inside. The folder has to belong to you.

| Asks | Runs |
|---|---|
| The whole folder: `rm -rf "$TMPDIR"`, `rm -rf "$TMPDIR"/*`, or a deleting `find` that starts there | `rm -rf "$TMPDIR/build-x"`, `rm -rf $TMPDIR/build-*`, `rm -rf /var/folders/<x>/<y>/T/build-x`, also under `/private/var` |
| The folders beside it, `C` and `0`, and another user's | |
| A link in it that leads elsewhere: `rm -rf "$TMPDIR/link/x"` | `rm "$TMPDIR/link"`, which deletes only the link |
| A delete deeper in it, such as `rm -rf "$TMPDIR/x/y"`, when the command [may put a link there](#links-the-same-command-makes) | `rm -rf "$TMPDIR/x"` in the same command |
| Everything in it, when the project itself is in there; and your home folder or Zest's own folders, should they be in there | |

### A command's own temporary files

A command may delete the temporary file or folder it made itself, as in `tmp=$(mktemp); trap 'rm -f "$tmp"' EXIT`. The same command must set the variable, once and for certain, in one of these ways:

- from `mktemp` alone, or from one `mktemp` that stands in for another, as in `$(mktemp -d || mktemp -d -t x)`. Zest must be able to read the template and the `-p` folder, and a delete in that folder must be one that runs. `$TMPDIR` and `${TMPDIR:-/tmp}` at their start count as read;
- in one step, as in `local tmp=$(mktemp -d)`, or declared first, as in `local tmp; tmp=$(mktemp -d)`. Such a variable counts only until its function ends, so a `trap … EXIT` set there asks unless it holds the value itself;
- with `export` or `readonly`, which count as a plain assignment. `declare` and `typeset` count as `local` in a function and as a plain assignment outside one.

The variable must stand in double quotes. After a folder from `mktemp -d` a plain name may follow, as in `"$dir/name"`. A `trap` may hold the value in quotes instead, as in `trap "rm -rf '$tmp'" EXIT`. Without the inner quotes it runs only when the path can't hold a space or a pattern: when `TMPDIR` and every word given to `mktemp` have only letters, digits and `/ _ . + - = :`.

It still asks when:

- the command moved something into the file or folder from outside it, with `mv`, `git mv`, `rsync --remove-source-files`, `tar --remove-files`, `zip -m`, `7z a -sdel`, `rar m` or a compressor that removes the file it packs, as in `zstd --rm .env -o "$tmp/env.zst"`, since what was moved would be gone for good: `trap 'rm -rf "$tmp"' EXIT; mv .env "$tmp/"; npm test`. The place of the move in the command doesn't matter, nor does a function, a loop, a shell string or a `cd` that hides the name. Copying in or moving out changes nothing, except for a delete deeper in a copied folder ([links](#links-the-same-command-makes));
- something else in the command can set the variable: another assignment, `read`, a loop, `eval`, a sourced file, the callback of `mapfile -C`, an assignment through another variable's name, as in `${!name:=x}`, a `local -n` without a target or with one Zest can't read, or the shell itself, as for `PWD`, `OPTARG` or `_`;
- the assignment may not have run, as after `test -e a &&`, or the `trap` is set before the `mktemp`;
- an option comes with the declaration, as in `local -r tmp=$(mktemp)`, or `local` stands outside a function;
- text that `sh`, `dash`, `ash`, `hush` or `ksh` reads uses `declare` or `typeset`, or `local` in `ksh`, since such a shell may not know the word;
- what follows can lead elsewhere: `"$dir/../x"`, `"$dir"/*`, `"$dir/"`, or a name that also exists directly under `/`.

## Deleting the project's `.git` folder

Kind: `no-undo`, off until you turn it on.

`.git` and anything in it, the project folder itself (`rm -rf .`) and a dot glob that matches `.git` (`rm -rf .*`) ask. So do other spellings of the project's path, such as `/tmp/…` for a project in `/private/tmp` on macOS, and a link that leads to `.git`.

A deleting `find` that starts at the project folder asks unless its tests can't match `.git` or anything in it:

| Asks | Runs |
|---|---|
| `find . -delete` | `find . -name '*.o' -delete` |
| `find . -type f -delete` | `find . -name node_modules -exec rm -rf {} +` |
| `find . -name '.g*' -delete` | `find . -path './build/*' -delete` |
| A name git itself uses, such as `HEAD` or `config` | `find . -maxdepth 1 -type f -name 'x*' -delete`, whose depth never enters `.git` |
| A pattern that could be a branch's name, such as `feature*` | `find . -name 'core.[0-9]*' -delete`, `find . -name '*.py[co]' -delete` and `find . -regex '.*\.o' -delete` |
| | `find . -not -path './.git/*' -delete`, when `.git` is a folder |
| | `find . -path ./.git -prune -o -type f -exec rm {} +` |

Zest doesn't look up your branches. A plain name such as `build` runs even when a branch such as `build/x` keeps a folder of that name inside `.git`.

## Deleting a folder that is its own git repository

Kind: `no-undo`, off until you turn it on.

A clone such as `vendor/lib` asks, since [`/undo`](commands.md#undo) can't bring its history back.

| Asks | Runs |
|---|---|
| `rm -r`, a deleting `find`, `rsync --delete` or `--remove-source-files` | `mv`, since a move keeps the repository |
| A repository deeper inside the deleted folder | One inside a folder that can be rebuilt, such as `node_modules`, or under `/tmp` |
| One whose `.git` is a file, as in a submodule or a linked worktree | One file in it by name: `rm -f vendor/lib/.git/config` |
| Only its `.git`, or a folder in that | A `find` whose tests can't match its `.git`: `find vendor -name '*.o' -delete` |
| `rsync --delete --exclude .git` with a filter, an `--include` or `--delete-excluded` | `rsync --delete --exclude .git` alone, and `-n` or `--dry-run` |
| Several files in its `.git` when it needs one of them: `rm -f vendor/lib/.git/*`, `rm -f vendor/lib/.git/config vendor/lib/.git/HEAD` | Several it can do without: `rm -f vendor/lib/.git/*.log`, `rm -f vendor/lib/.git/hooks/*` |

A repository needs `HEAD`, `packed-refs`, `shallow` and everything in `objects`, `refs`, `reftable`, `logs` and `modules`: without one of them git no longer takes the folder for a repository, or it loses commits, branches, stashes or a submodule's history. Without the others, such as `config`, `index` or `hooks`, the commits stay. Zest counts the files that exist and that one command deletes, over all the repositories in the project, and the prompt names one that is needed: ``autopilot asks: it deletes several files a git repository inside the project needs, which `/undo` can't bring back: vendor/lib/.git/HEAD``. A single file runs whichever it is.

A repository whose folder [isn't named `.git`](#git-hooks-and-git-config), such as a bare `lib.git`, counts the same: deleting it, a folder in it or a folder that holds it asks, and so does a `find` that deletes something it needs.

## Deleting what git ignores

Kind: `no-undo`, off until you turn it on.

Deleting a file or folder of the project that git ignores, such as `.env` or a data folder, asks, since [`/undo`](commands.md#undo) can't bring it back. That holds for `rm`, `rmdir`, `unlink`, `shred -u`, `srm`, `trash`, `trash-put`, `rmtrash`, `gio trash`, `gio remove`, a deleting `find`, `rsync --delete`, a [compressor](#compressors) that removes the file it is given, such as `gzip`, and an [archiver](#archivers-that-delete-what-they-pack) that deletes what it packs, such as `zip -m`.

A file git tracks although an ignore rule names it asks as well, though `/undo` covers it: autopilot goes by the rules alone.

**What runs although git ignores it,** since it can be made again:

- these folders and what is in them: `node_modules`, `bower_components`, `dist`, `build`, `out`, `target`, `coverage`, `htmlcov`, `.next`, `.nuxt`, `.output`, `.svelte-kit`, `.turbo`, `.vite`, `.parcel-cache`, `.cache`, `.angular`, `.nyc_output`, `__pycache__`, `.pytest_cache`, `.mypy_cache`, `.ruff_cache`, `.tox`, `.venv`, `venv`, `.gradle`, `.terraform`, `.dart_tool`, `DerivedData` and every folder whose name ends in `.egg-info`;
- these files, when the command deletes them with the folder they are in or through a `find`, as in `find . -name '*.pyc' -delete`: `.DS_Store`, `Thumbs.db`, `*.pyc`, `*.pyo`, `*.class`, `*.o`, `*.tsbuildinfo` and `.eslintcache`.

**Which paths Zest judges:**

- the ones the command names;
- the ones a pattern matches, read as bash reads it, with `[!a]`, `[[:alpha:]]` and the `dotglob`, `globstar`, `nocaseglob` and `GLOBIGNORE` settings the command makes. The prompt names one: `logs/*.log, which matches logs/a.log`;
- with `globstar` on, and in `zsh -c`, what `**` finds behind a link to a folder, one link deep, since bash 4.3 and later go through it: `rm -f pkg/**/f` asks when `pkg/out` leads outside the project. `***`, which only `zsh` knows, counts through every link;
- what is in a folder that `rm -r` or a deleting `find` empties: `rm -rf app` asks when only `app/.env` is ignored, and names it. So do `find . -name '*.log' -delete` and `find . -name app -exec rm {}/.env \;` when they reach an ignored file.

Zest looks through up to 100,000 files and folders, for up to 2 seconds in all. It asks when that isn't enough, when it can't open one of the folders, and sooner when many files meet many ignore rules.

**Which ignore rules Zest reads:**

- the `.gitignore` files, `.git/info/exclude` and `~/.config/git/ignore`. In a linked worktree or a submodule it reads the exclude file git uses there. It runs no git for this, and doesn't read a file that `core.excludesFile` names;
- it goes by the rules alone, not by what git tracks, so a committed file that matches a rule asks too;
- on a disk that takes both letter cases for one name, `rm .ENV` counts as `.env`. As in git, that holds for the letters `a` to `z` only, so a rule `É.log` doesn't cover `é.log`;
- a rule with brackets, such as `*.log[[:digit:]]`, counts as git reads it, and a byte order mark at the start of the file is skipped;
- a `.gitignore` that is a symbolic link doesn't count, since git doesn't follow it. A delete under an ignore file Zest can't read in full asks and names that file.

**`rsync --delete`** is judged as `rm -rf` of its destination, whatever its sources hold: `rsync -a --delete src/ app/` asks when `app/.env` is ignored. A source without a `/` at its end, as in `rsync -a --delete src app/`, empties only `app/src`.

| Runs | Asks all the same |
|---|---|
| An `--exclude` keeps the ignored file: by name (`--exclude .env`, `--exclude '*.log'`), by its path in the destination (`--exclude /conf/.env`), in a brace list (`--exclude={.env,'*.log'}`) or as a line of the `--exclude-from` file | A filter, an `--include` or `--delete-excluded` comes with it. That includes `--filter=':- .gitignore'`, which macOS's own rsync accepts and ignores |
| The destination is on another machine: `host:/srv/data/`, `"deploy@$HOST:/srv/www/"` | The exclude file includes a name again with `+`, or can't be read |
| `-n` or `--dry-run` | `--exclude '**/.env'` with an ignored `.env` in the top folder, since the pattern keeps only the ones below it |

## Git hooks and git config

Kind: `git-hooks`, off until you turn it on.

Git runs hooks, and its config can point it at other hooks or programs (`core.hooksPath`, `core.fsmonitor`). So these ask, by the edit tool or by any writer listed under [Writing to your settings](#writing-to-your-settings), in any letter case and through links:

- a file in the `hooks` folder of a `.git` folder;
- a `.git` folder's `config`, `config.worktree` or `commondir`, a file that sends git to the hooks and config of another folder;
- replacing a `.git` itself;
- the same in the repositories git keeps inside it: one for each submodule in `.git/modules`, such as `.git/modules/libs/deep/hooks/pre-push`, also for a submodule of a submodule, and one for each linked worktree in `.git/worktrees`. Replacing such a folder, or one above it, asks as well;
- the `hooks` folder, `config`, `config.worktree` and `commondir` of a git repository whose folder has another name, and the same in its `modules` and `worktrees`: one from `git init --separate-git-dir` or `git init --bare`, or a `.bare` folder with worktrees beside it.

For a repository by another name, Zest looks on the disk before the command runs: a folder counts when it holds `objects` and `refs`, or `HEAD` with a `commondir`, and when Zest can't look into it. An ordinary folder named `hooks` or file named `config` runs. A write that names only the repository's own folder asks as well, as in `cp -r new/. store`, `tar -xf a.tar -C store` or `ln -sfn new store`. One into a repository that the same command makes runs.

A submodule's name can hold slashes, so Zest can't always tell its folder from a file in it. In `.git/modules` a write therefore asks unless it is to a file that git only reads as data: `HEAD`, `ORIG_HEAD`, `FETCH_HEAD`, `MERGE_HEAD`, `COMMIT_EDITMSG`, `MERGE_MSG`, `description`, `index`, `packed-refs`, `shallow`, `info/exclude`, `info/attributes` or `info/sparse-checkout`.

| Asks | Runs |
|---|---|
| `git config` that changes a setting: a key with a value, `set`, `unset`, `edit`, `rename-section`, `remove-section`, `--add`, `--replace-all`, `--unset`, `--unset-all`, `--rename-section`, `--remove-section`, `-e`; also as `git -C . config`, with `--system` or `--worktree`. With `--global`, or `-f` and a file in your home folder, it is the kind `home-settings` | `git config` that reads: `git config <key>`, `get`, `list`, `--get`, `--get-all`, `--get-regexp`, `--list` |
| `git config --file .git/config a.b c` or `-f ~/.gitconfig a.b c`, judged as a write to that file | `git config --file own.cfg a.b c` |
| `git config branch.$B.remote`, since a variable without quotes could add a second word, the value to set | `git config "branch.$B.remote"` and `git config --get "remote.$R.url"` |
| `git init` and `git clone` with `--template`, `git clone` with `-c` or `--config` | `git -c key=value`, unless the key names [a program git would run](#git-work) |
| | A write to any other file in `.git`, such as `.git/description` or `.git/modules/lib/description`, and to other [protected paths](config.md#protected-paths), such as `Makefile` or `.github/workflows/` |

## Edits of secret-looking and read-only files

Kind: `protected-files`, off until you turn it on.

- An edit with the edit tool of a file with [a secret-looking name](read.md#when-it-asks) asks, such as `.env`, `id_rsa` or `server.pem`, in any letter case. So does one of `.env.example`, `.env.sample` or `.env.template`, which only a read or search leaves out. Zest doesn't read the file before you approve, so the model can't learn what it holds from whether `old_text` matched. A shell command that writes such a file isn't checked.
- An edit with the edit tool of a file nobody has write permission for asks, in the project or outside it, also through a link. The edit tool replaces the file where a shell write would fail. The prompt says `autopilot asks: an edit of a read-only file, which the edit replaces anyway`.
- When both hold, the prompt names both: `autopilot asks: an edit of a secret-looking file: .env; a read-only file, which the edit replaces anyway`.

## Git work

Kinds: `git push` and its like are `publish`, on until you turn it off. So are `delete-outside`, for a delete or a move outside the project, and `zest-rules`, for a change of files in Zest's own folder. What loses work is `git-discard`, what runs a program is `git-hooks`, and a git word Zest can't read is `unreadable`, all off until you turn it on.

| Command | Asks | Runs |
|---|---|---|
| `git push` | always, also as `git -C . push` or `git --git-dir="$D" push`, and `git send-pack`, `git subtree push` and `git lfs push` | `git subtree pull`, `git lfs pull` |
| `git reset` | `--hard` | anything else |
| `git clean` | without `-n` or `--dry-run`; outside the project, by whatever names the folder: `cd`, `-C`, `--work-tree`, `--git-dir`, `GIT_WORK_TREE`, `GIT_DIR`, a path that climbs out or [a path from the top of the repository](#paths-git-reads-its-own-way), it asks as a delete there | with one of them |
| `git rm`, `git worktree remove` | of a path outside the project, by the same names, or of one Zest can't read: `git -C ../other rm -r .`, `git worktree remove ../other`, `git rm "$X"`, `git ls-files \| xargs git rm`, `git rm --pathspec-from-file=list` | in the project; `git rm --cached` and `-n` |
| `git mv`, `git worktree move` | when what it moves is outside the project or Zest can't read it | in the project; `git mv -n` |
| In Zest's own config or state folder, or a folder outside the project that holds one | a command that changes the files there: `git checkout`, `restore`, `switch`, `reset --hard`, `stash`, `pull`, `merge`, `rebase`, `cherry-pick`, `revert`, `am`, `apply`, `rm`, `mv`, `checkout-index`, `read-tree -u`, `submodule update`, `add` or `deinit`, `sparse-checkout set`, `bisect good`, `filter-branch`, `mergetool`, `rerere`, `lfs pull`, `subtree merge` and the like; from anywhere, `git merge-file` and `git checkout-index --prefix` that write there | `git status`, `log`, `stash list`, `submodule status`, `bisect log`, `sparse-checkout list`, `apply --check`, `rm --cached` |
| `git checkout` | with `--`, `-f`, `-p`, `--ours`, `--theirs` or `--pathspec-from-file`; with a second word, which is a path (`git checkout HEAD a.go`); with a word no branch can have as its name (`.`, `./`, `:/`, `.env`, `src/`, `'*.go'`, `./$X`, `src/{a,b}.go`) | `git checkout <branch>`, and `-b`, `-B` or `--orphan`, which make one |
| `git switch` | `-f`, `--discard-changes` | anything else |
| `git restore` | of the working tree | `--staged` alone |
| `git stash` | `drop`, `clear` | anything else |
| `git branch` | `-D`, `-d` with `-f` | `-d` |
| `git submodule foreach`, `git bisect run`, `git rebase -x` | when the command they are given would ask, in a folder Zest can't name: `git submodule foreach 'rm -rf build'` | `git rebase -x 'go test ./...' main` |

Everything else in git runs, `git rebase`, `git commit --amend` and aliases from your git config included. Git can recover most of it. Zest can't tell a branch from a file in `git checkout <name>`, so that runs too.

**Git running another program** asks: `git difftool -x`, `git grep -O`, `git filter-branch`, `--upload-pack`, and `git -c` or `--config-env` with a key that names a program, such as `alias.x`, `core.pager`, `core.editor`, `core.sshCommand`, `core.hooksPath`, `diff.external` or `credential.helper`. Harmless values run, as in `git -c core.pager=cat log`:

- an empty value, `/dev/null`, `0`, `:`, `cat`, `less`, `true` or `false`;
- for a pager, `less` or `delta` with plain options, such as `less -FRX`;
- for `credential.helper`, `cache`, `store` or `osxkeychain`.

**A word Zest can't read** asks in these places, and otherwise doesn't:

- the subcommand, as in `git $X`;
- the value of one of git's own options, other than `-C`, `--git-dir`, `--work-tree` and `--namespace`. A variable in a `url.…` or `http.…` key, such as a token, doesn't ask;
- in `git push`, `reset`, `clean`, `restore`, `stash` or `branch`, or in a `git config` that may change a setting;
- in a path of `git clean`, `rm`, `mv` or `worktree remove` or `move`, as the kind `delete-outside`;
- in place of the word after `git subtree` or `git lfs`, as in `git lfs $X`.

**Words `xargs` adds** count like words you wrote when the command line shows them: from `echo` or `printf` with plain words, or from a here-document or here-string of up to 4 KiB. With `-I` each line makes a command of its own, and with `-n1` each word. One Zest can't see counts as an operand, such as a branch or a file.

| Asks | Runs |
|---|---|
| `echo --hard \| xargs git reset` | `echo main \| xargs git branch -d` |
| `xargs git branch -D`, for its own `-D` | `git branch --merged \| xargs git branch -d` |
| A subcommand or an option from `xargs`: `xargs git`, `xargs -I% git %`, `git branch -%` | |

A letter in an option's value isn't an option: `git clean -fdx -e.env` asks.

### Paths git reads its own way

Git takes a path that starts with `:/` or `:(top)` from the top of the repository, not from the folder the command runs in. So `git clean -fdx :/` asks when the project is only a folder of a larger repository, and when Zest finds no repository; in a project that is a repository of its own it runs. In a project inside a larger repository, a command that changes the whole tree, such as `git reset --hard` or `git pull`, also asks when that repository holds Zest's own folder. `git worktree remove NAME` finds a worktree by the end of its path wherever that is, so it asks unless NAME is the path of a worktree in the project, such as `.worktrees/wt1`, or the same command adds it under that very name.

## Writing to your settings

Kind: `home-settings`, off until you turn it on.

A write asks when it goes to a file or folder in your home folder whose name there starts with a dot, such as `~/.bashrc`, `~/.zshrc`, `~/.gitconfig` and anything in `~/.ssh` or `~/.config`. Zest's own config and state folders are such folders too, unless `ZEST_HOME`, `XDG_CONFIG_HOME` or `XDG_STATE_HOME` [moves them](files.md); a write there [asks wherever they are](commands.md#zest-commands-that-change-zests-rules), and the prompt names Zest's own folder rather than your settings.

### Which commands count as writers

| Kind | What counts as written |
|---|---|
| Redirections | the file after `>`, `>>`, `&>` or `>&` |
| Copying and linking | the destination of `cp`, `mv`, `install`, `ln`, `link`, `rsync`, `scp`, `gio copy` and `gio move`, when it is on this computer, also given with `-t` or `--target-directory`, and every folder `install -d` makes |
| Plain writers | the files of `tee`, `truncate`, `touch`, `shred` without `-u`, `dd of=`, `sort -o`, `shuf -o`, `base64 -o`, `openssl -out` and `-keyout`, and `sponge`; the second file of `uniq` and `xxd`; the file `script` records to, also with `-O`, `-I`, `-B` or `-T`; the `-o` file of `strace` and `time` |
| Builders and splitters | the `-o` file of `go build` and `go test`, or the folder they run in when `go build`, `go test -c` or a `go test` that profiles leaves its program there without one, and what `-coverprofile`, `-cpuprofile`, `-memprofile`, `-blockprofile`, `-mutexprofile`, `-trace` and `-outputdir` name, also with `test.` before the name, all counted from their `-C` folder; the `-o` or `--output` file of `cc`, `c++`, `gcc`, `g++`, `clang` and `clang++`, also with a version in the name, as in `gcc-14`, or the folder they run in without one, and their `-MF` and `-MJ` files, while `-fsyntax-only` writes no output; the files `split` and `csplit` make, by the prefix they are given; the files `yq -i` edits |
| Databases | the file `sqlite3` opens, also as a `file:` address, unless `-readonly` or statements that only read come with it, such as `select …` or `.schema`; the file that `.backup`, `.save`, `.clone`, `.output`, `.once`, `.log` or `.excel` names |
| Editors | the files of `sed -i`, macOS `sed -I`, `perl -i`, `ruby -i`, `gawk -i inplace`, `ed` and `ex`, and of `vim`, `nvim` or `vi` with commands to run (`-c`, `--cmd`, `+cmd`, `-S`, `-s`, `-es`) |
| Formatters and converters | the files `black`, `shfmt -w` and the like rewrite, the `--output-file` of `ruff`, and the files `dos2unix` converts, with `-n` the second of each pair, not the one it only reads |
| Patches | the file `patch` is given, its `-o` and `-r` files and the folder it works in, also with `-d`; the `--directory` of `git apply --unsafe-paths` |
| Git output | `--output`, and the `-o` of `git archive` and `git format-patch` |
| Downloads | what `curl` saves with `-o`, `-O`, `--output` or `--output-dir`, and `wget`, also with `-O`, `--output-document` or `-P`; their cookie, header and log files (`curl -c`, `-D`, `--trace`, `--stderr`, `wget -o`, `-a`, `--save-cookies` and the like) |
| Copying and archiving on macOS | the destination of `ditto` and of `pax -rw`, the folder `ditto -x` unpacks into, the archive `ditto -c` writes, and the folder `cpio -p` copies into |
| Archives | the folder `tar` or `bsdtar` unpacks into, also with `-C`, `--directory` or `--one-top-level`, and `unzip`, also with `-d`; the folder `pax -r` and `cpio -i` unpack in and the members they name, and the archive `pax -w -f` and `cpio -o -O` write |
| Zip archives | the archive `zip` makes, or the `-O` or `--output-file` one instead, and its `-lf` log, with the `.zip` or `.log` that `zip` adds to a name without a dot |
| 7-Zip and RAR archives | the archive `7z a` or `rar a`, `f`, `m` or `u` makes, with the `.7z` or `.rar` added to a name without a dot. Also the folder that `7z x`, `rar x`, `unrar x` or the same with `e` unpacks into, given with `-o` or `-op` or as the folder at the end, and the members they name there |
| Encryption | the `-o` or `--output` file of `gpg`, and its `--log-file`, `--logger-file`, `--status-file` and `--attribute-file` |
| Property lists | the `-o` file of `plutil`, or else the file that `-convert`, `-insert`, `-replace`, `-remove`, `-create` or `-extract` rewrites |
| Clones | the folder `git clone`, `git worktree add` or `move`, `git submodule add`, `gh repo clone` or `gh gist clone` fills, also with `--separate-git-dir`, `git --work-tree` or `GIT_WORK_TREE`. Without a named folder it is the one git names after the repository |
| Compressors | [the file they write](#compressors) |
| The edit tool | the file it edits |

### Which paths ask

| Asks | Runs |
|---|---|
| `cd ~/.config && git clone …/nvim` | `mkdir -p ~/.config/new` and `git init ~/.config/new`, which put nobody's files there |
| `echo x >> bl`, when `bl` is a link to `~/.bashrc`, whether or not that file exists | |
| `echo x > up/../.zshrc`, when `up` is a link to a folder in your home folder: `..` counts from the folder the link leads to, also when the same command moved the link there. After `cd up`, the shell's own `cd ..` goes back, and Zest judges both folders; `cd up/..` and `cd -P up/..` are judged the same way, and a `cd` that `CDPATH` can lead elsewhere asks while `unreadable` is on. A wildcard before `..`, as in `u*/../.zshrc`, is judged by the folders it matches | `cp a sub/../b`, when `sub` is a folder of the project |
| `echo x > /System/Volumes/Data/Users/you/.zshrc` on macOS, the same file as `~/.zshrc` | |
| `ln ~/.bashrc bl; echo x >> bl`: a link the same command makes with `ln`, `link` or `cp -s` or `-l` counts, in any letter case, also after the command moves it or copies it as a link (`mv bl b2; echo x >> b2`, `cp -P`), in a folder that `tmp=$(mktemp -d)` made (`"$tmp"/bl`), and when a wildcard names it (`b*`) | |
| `mv d e; echo x >> e/home/.bashrc`, when `d/home` is a link to your home folder: a link inside a folder that the command moves, copies or packs and unpacks counts at its new place, whether it was there before or the command makes it, also after a second move. That goes for `mv`, `git mv`, `cp`, `rsync`, `ditto`, `cpio -p` and `pax -rw`, and for `tar`, `zip -y`, `cpio` and `pax` when the same command packs and unpacks | The same when the link stays in the project, as those in `node_modules/.bin` do; `cp -RL d e`, which copies what a link leads to; a link in an archive that another command made, in one that `ditto -c -k` or `find … \| xargs tar -cf` makes, in one whose names `tar -s`, `--transform`, `--one-top-level` or `pax -s` change on the way, or in a folder that `find -exec mv` moves: **Zest doesn't look for those** |
| `tar -xf dots.tar -C ~ .zshrc`, which names the file | `tar -xf dots.tar -C /Users/other` and `patch -d /Users/other < x.diff`: **Zest doesn't look into an archive or a patch**. Into `~` the same asks while `zest-rules` is on, [since Zest's own folder is in there](#unpacking-above-zests-own-folder) |
| `~/.ssh/$X`, `"$HOME/.config/$F"`, `~/.zsh{rc,env}`: the start already lies in your settings | `~/$X`, unless the command itself gives `X` a value Zest can read |
| `cd ~/.ssh; echo x > "$F"` | |
| `cd ~ && cd .ssh` and a relative write there | |
| `find ~/.config -name '*.toml' -exec sed -i … {} +`, or one that starts at your home folder or above it | the same `-name '*.toml'` in the project |
| `grep -rl old ~/.config \| xargs sed -i …`, also with a loop | `grep -rl old src/ \| xargs sed -i …` with no repository in `src`; [one that can reach `.git` asks](#changing-files-inside-a-git-folder) |
| a writing `find -L` in the project that meets a link to your settings, or to a folder that holds them | |

- When only the start of a path can be read, the prompt says `autopilot asks: it may write to a settings file in your home folder, whose name Zest can't read: ~/.ssh/$X`. The same goes for `.git/hooks/$H` and Zest's own folders.
- A path that starts with `~` or `$HOME` counts as in your home folder also after the command changes `HOME`. The prompt then says that it may write there.
- A `cd` to a relative folder counts from each folder before it. A relative write after more folder changes than Zest can follow asks while `unreadable` is on: `it changes folder too many times to follow`.
- Each file a pattern matches is judged as if it were written out. For the sources of `cp`, `mv`, `install`, `ln`, `link` or `rsync` that happens when the pattern itself would ask: `cp template/.* .` runs when `template` holds no `.git`, and asks when nothing matches or when `-r` could take the folder above along.
- Copying what a folder holds, as in `cp -r template/. .`, `cp -r template/ .`, `cp -rT template .`, `rsync -a template/ .`, `ditto template .` or `cd template && pax -rw . ..`, is judged by the names at the top of that folder that start with a dot, except those `rsync` is told to exclude. When Zest can't look into the folder, as when the same command makes it, it asks as `template/.*` would. So does `cpio -p` or `pax -rw` with names from its input: `find template | cpio -pdm ~` asks.
- Listing or checking writes nothing: `pax -f`, `cpio -it`, `plutil -p`, `-lint`, `-extract … raw` and `-o -`, `gpg -o -`, `zip -sf` and `zip -` run.

### Archivers that delete what they pack

| Program | Deletes what it packs with |
|---|---|
| `tar`, `bsdtar` | `--remove-files` |
| `zip` | `-m` |
| `7z`, `7za`, `7zr`, `7zz` | `a` with `-sdel` |
| `rar` | the command `m` or `mf`, or `a`, `u` or `f` with `-df` or `-dw` |

- Each file it packs is judged as [deleting outside the project](#deleting-outside-the-project) and [deleting what git ignores](#deleting-what-git-ignores) say, and a folder as `rm -r` of it would be, also when an option such as `--exclude` leaves the ignored file out. For `7z` that includes a name after `-i!`.
- With no file named, `7z` packs the whole folder it runs in, and `rar` every file in it, so that is what is judged.
- Names that come from a list or the input can't be seen, so such a command asks.

### Compressors

A compressor is judged by the name it writes, not only by the one it is given. That covers `gzip`, `pigz`, `bzip2`, `lbzip2`, `pbzip2`, `xz`, `pixz`, `lzma`, `lzip`, `plzip`, `lrzip`, `lrz`, `p7zip`, `compress`, `zstd`, `zstdmt`, `pzstd`, `lz4`, `brotli`, `lzop` and their unpackers, such as `gunzip`, `lrunzip`, `lrzcat` and `lrzuntar`.

| Command | Writes |
|---|---|
| `gunzip -k ~/.zshrc.gz` | `~/.zshrc` |
| `gunzip .git/config.gz` | `.git/config` |
| `gzip -k ~/.zshrc` | `~/.zshrc.gz` |
| `gunzip x.tgz` | `x.tar` |

- The file it is given counts too when the command removes it, and is judged as `rm` of that file would be: [outside the project](#deleting-outside-the-project) it asks. `zstd`, `zstdmt`, `pzstd`, `lz4`, `brotli`, `lzop`, `lrzip`, `lrunzip`, `lrzcat` and `lrzuntar` remove it only when told to: with `--rm`, `brotli` also with `-j`, `lzop` with `-U` or `--delete`, the four `lrzip` programs with `-D` or `--delete`. The others remove it unless `-k` or `-c` is given, or, for `lzip`, `plzip` and `pixz`, a file to write to.
- The file after `zstd -o` or `brotli -o`, the folder after `--output-dir-flat` and the second name `lz4` takes count as written. Files that `xz --files` or `zstd --filelist` reads from a list aren't seen, so such a command asks when it would remove them.
- With `-N`, or a suffix after `-S` that Zest can't read, the name can't be known. It then asks when the file lands in your home folder itself, in your settings or in a folder the rule on [git hooks](#git-hooks-and-git-config) protects.
- `-c`, `-l` and `-t` write no file, and neither does `lrzcat`. With `--rm`, `lz4 -c`, `pzstd -c`, `brotli -c` and `brotli -t` still remove the one they are given, and so do `lzop -U -c` and `lrzip -t -D`.
- With `-r`, your home folder or a folder above it asks, and so does a folder with a `.git` directly in it.

### Unpacking above Zest's own folder

Kind: `zest-rules`, on until you turn it off.

An archive can hold a `.zest`, and Zest can't know that before the command runs. So unpacking into a folder that holds Zest's own config or state folder, such as your home folder, asks whatever the archive holds, also when the command names what to unpack: `it may write to Zest's own config or state folder: ~`.

| Asks | Runs |
|---|---|
| `tar -xf a.tar -C ~`, `unzip a.zip -d ~` and `cd ~ && tar -xf a.tar`, and the same with every other program that unpacks in the table above | `tar -xf a.tar`, `tar -xf a.tar -C sub` and `tar -xf a.tar -C ~/docs`; `tar -tf a.tar` and `unzip -l a.zip`, which only list |
| `patch -d ~ < x.diff`, since a patch names its files itself | `patch -p1 < x.diff` in the project |
| `rsync -a host:x/ ~`, `rsync -a host:. ~`, `rsync -a host::module ~` and `scp -r 'host:x/*' ~`, which bring all that a folder or module on another computer holds, and `rsync --files-from=list x/ ~`, whose names are in a file | `rsync -a host:x ~`, which names what it brings, also as `host:{a,b}.txt`, where your shell expands the braces, and with a variable or an IPv6 address as the computer, as in `"$H:x"`; with braces for the other computer to expand, as in `'host:{a,b}'`, or a variable in the path, it asks |

## Changing files inside a `.git` folder

Kind: `git-hooks`, off until you turn it on.

A command that changes the files a search finds can break a repository, and [`/undo`](commands.md#undo) can't bring that back. It asks when the search can reach the project's `.git`, that of a repository deeper inside, or the `.git` file of a linked worktree or a submodule: `autopilot asks: it can change files inside a .git folder: .git`. Zest looks through the folder and asks only when a file in `.git` passes the tests.

| Asks | Runs |
|---|---|
| `find . -type f -exec sed -i … {} +`, also with `-execdir` or `xargs`, and `fd -H -t f -x sed -i …` | `find . -name '*.go' …`, `find . -type f -not -path '*/.git/*' …`, `find . -name .git -prune -o -type f …`, `fd -t f -x sed -i …`, which skips `.git` |
| `grep -rl old . \| xargs sed -i …` | `grep -rl --include='*.go' …`, `grep -rl --exclude-dir=.git …`, a list `grep -v '/\.git/'` filters before `xargs` |
| `sed -i … $(grep -rl old .)`, also with backticks, a variable or an array: `files=$(grep -rl old .); sed -i … $files` | `grep -rl old src/` and `find src -type f …` with no repository in `src`; `git grep -l old`, which never lists `.git` |
| `rg -l old` with `--hidden`, `-.` or `-uu` | `rg -l old`, which skips `.git`, or one of those with `-g '!.git'` |
| A search that starts at `.git` or in it: `rg -l old .git`, `grep -l old .git/HEAD`, `find .git/refs -type f` | A repository in a folder that can be rebuilt, such as `node_modules`, when the search starts above that folder |
| `find . -type f \| while read -r f; do sed -i … "$f"; done`, also as a `for` loop over `$(find …)`, with `mapfile`, a function or a shell string that takes the names as `$1` or `"$@"` | |
| A `find` with `-L` or `-follow` that meets a link to a `.git` | |

- These programs count as `sed -i` does: `dos2unix`, `gzip`, `bzip2`, `xz`, `black`, `isort`, `ruff`, `autopep8 -i`, `yapf -i`, `clang-format -i`, `shfmt -w`, `ruby -i`, `gawk -i inplace`, `ed`, `ex` and `sponge`. `gofmt -w` and `prettier --write` don't, since they leave the files in `.git` alone.
- A repository whose folder [isn't named `.git`](#git-hooks-and-git-config) counts too, and the prompt names it: `autopilot asks: it can change files inside a .git folder: vendor/lib.git`. Two kinds of search aren't looked through for one: a `find` that leaves out `.git` by its name (`-name .git -prune`) or picks files by a name that no file in `.git` has, and `rg` or `fd` without the options that show hidden files.
- When the folder is too large to look through, it asks and says so.
- A list `fd` or `fdfind` prints counts as one `find` prints, for your settings too: `fd -H . | xargs sed -i …` asks and `fd -e go | xargs sed -i …` runs. A command that writes also asks when Zest can't tell which paths come out: `it changes files that fd finds, and Zest can't tell which`. That holds for [what hides them from `fd -x`](#deleting-outside-the-project), and for a list
  - with `--format`, `--path-separator`, `-l` or `--base-directory`;
  - with `-a` that `grep` filters by name;
  - that a command `fd` runs prints, other than `grep -l`.
- Zest doesn't follow a list that goes through a file, as in `sed -i … $(cat list.txt)`, or one that `echo` prints into `xargs`.

## Downloads and programs Zest can't see

Kinds: `downloads` covers a download piped into a shell or an interpreter, and one in an interpreter's `-c`. Every other script Zest can't see is `unreadable`, also one that holds a download: `sh -c "$(curl …)"`, `eval`, `bash <(curl …)`, `source <(curl …)`, a here-document or a here-string. Both are off until you turn them on; turn on both to be asked about every download that runs.

**A shell** asks when it reads its script from a pipe (`curl … | sh`, or a program that starts a shell when no command follows, such as `curl … | unshare -r`), a here-document or `>(…)` (`curl … | tee >(bash)`), when its shell string holds downloaded words (`curl … | xargs -I% sh -c 'echo %'`), and when Zest can't read which script it runs: `bash <(…)`, `bash $X`, `source <(…)`, `. "$X/env.sh"`. What an [extension gives a command as input](extensions.md#exec) counts as piped into it.

**An interpreter** asks when Zest can't see its program. That covers `python`, `node`, `perl`, `ruby`, `php`, `deno`, `bun`, `pipx`, `lua`, `luajit` and `osascript`, also with a version in the name, such as `python3` or `lua-5.5`, or behind `uv run` or `poetry run`.

| Asks | Runs |
|---|---|
| `curl … \| python3 -`, `curl … \| uv run -`, a program from `<(…)` or an open file such as `/dev/fd/3` | A script file: `python3 script.py`, `curl … \| bash parse.sh` |
| `python3 -c "$(curl …)"`, `code=$(curl …); python3 -c "$code"`, `curl … \| python3 -c "$(cat)"` | A program that is all in the command: `python3 -c '…'`, `python3 - <<'EOF'`, `cat <<'EOF' \| python3 -` |
| A here-document or here-string that runs `$(…)` or backticks, or uses a variable set from them or from input Zest can't see | A program in the command that reads a pipe as its data: `curl … \| python3 -c '…'` |
| `deno run`, `deno serve`, `uv run` or `pipx run` given a web address: `deno run "https://example.com/$V"` | A module: `python3 -m json.tool` |
| `curl … \| perl -c`, which runs `BEGIN` blocks | Checking a script or printing a version or help: `node --check`, `php -l`, `ruby -c`, `bash -n`, `sh -n`, `zsh -n`, `--version`, `--help`, `node -v`, `python3 -V`, `perl -v` |

- A variable counts as downloaded when any way the command sets it is: an assignment, `read`, `mapfile`, `printf -v`, `for`, `set --`, `${x:=…}`, `env NAME=…`, another name from `declare -n`, or the arguments of a function or of `bash -c`. One the command never sets has the value from your environment and doesn't ask.
- A program after a pipe reads the pipe, unless Zest can prove that it doesn't. A `$(…)` in the program is ruled out when it holds only programs that read no input, such as `date`, `pwd` or `git rev-parse`, a here-document, or `cat`, `cut`, `grep`, `head`, `jq`, `sed`, `sort`, `tail` or `wc` with short options Zest knows and files whose names are written out. So `curl … | python3 -c "$(cat x.py)"` runs, while `"$(cat $F)"`, `"$(cat *.py)"` and `"$(sed 'r x' x.py)"` ask.
- After a pipe, a script path runs when it ends in a file name that is written out, as in `python3 "$DIR/x.py"`. `python3 $X` and `python3 $(…)` ask, since they can be empty or `-`.
- A quoted name that `read` sets in the `while` loop around it counts as such a file, as in `find . -name '*.js' | while read -r f; do node "$f"; done`. It asks when a download feeds the loop, when Zest can't tell what does (`read -u 3`), when the loop also sets the name another way (`local f` or `declare f` before the loop is fine), and when the command reads another input than the loop's (`cat x | node "$f"`).
- `uv run` takes as a script a quoted word that ends in `.py` (`uv run "tests/$t.py"`), the quoted name of a `for` loop over such words, and a quoted name `read` sets as above when nothing follows it.

## Cloud tools and GitHub

Kinds: `cloud`, on until you turn it off. Installing an add-on is `downloads`, and a subcommand Zest can't read is `unreadable`, both off until you turn it on.

| Tool | Asks | Runs |
|---|---|---|
| `terraform`, `tofu` | `apply`, `destroy` | the rest |
| `kubectl` | every other command, also `exec`, since what it runs can change anything | `get`, `describe`, `logs`, `diff`, `rollout status`, `config`, `port-forward` and the like, and one with `--dry-run` (given twice, the last counts) |
| `helm` | every other command, also installing a plugin, which downloads a program | `list`, `status`, `template`, `lint`, `repo` and the like, and one with `--dry-run` |
| `gh` | every other command, also `gh codespace ports visibility`, which can open a port to everyone, an extension's own command, and `gh extension exec`, `install` and `upgrade` | `list`, `view`, `status`, `diff`, `checks`, `watch`, `download`, `clone`, `checkout`, `gh search`, `gh auth`, `gh config` and the like |
| `gh api` | anything else, and one with an option Zest doesn't know | a `GET`, or a `graphql` query whose text Zest can read and that holds no `mutation` |
| `aws`, `gcloud`, `az` | commands that delete: `aws s3 rm`, `aws s3 sync --delete`, `aws ec2 terminate-instances`, `gcloud compute instances delete`, `gcloud firestore bulk-delete`, `az group delete`, `az redis flush`, `az rest --method delete`; and those that move something out of a bucket: `aws s3 mv s3://… .` | **the rest, also those that create or change** |
| Other cloud tools, such as `gsutil`, `eksctl` or `pulumi` | only when they are on your [ask list](config.md#the-ask-list) | everything |

- A command that ends with `--help` runs, as does a `gcloud` or `az` command with `--help` anywhere, unless a help flag is also set to something else, as in `--help=false`.
- One whose subcommand Zest can't read for certain asks: `kubectl $VERB`, `gcloud compute instances $VERB`, one with a `--` or an option Zest doesn't know before it, or one where a pattern or brace list may stand for it, as in `gcloud projects {delete,my-project}`.
- For `gcloud` and `az`, a variable that is only a name or a value doesn't ask, as in `gcloud storage rsync "$DIR" "gs://$BUCKET"`.

## Disks

Kind: `disk`, on until you turn it off.

`mkfs` asks, and so does `dd` writing to a device under `/dev/`, other than `/dev/null`, `/dev/stdout` and `/dev/stderr`. Zest follows the path first, so `//dev/sda`, `../dev/sda` and a name after `cd /dev` count too.

## Commands Zest can't read or check

Kind: `unreadable`, off until you turn it on.

- **Can't read:** a command that doesn't parse, whose lines and parts Zest then judges one by one for the other kinds, each one that parses by itself, one whose program name Zest can't read (`$CMD foo`, unless [the command itself sets the variable](#a-program-a-variable-names)), a `bash -c` string, `eval` or `trap` text Zest can't read, a shell whose startup file comes from a substitution or its input (`bash --rcfile <(…)`, `BASH_ENV=<(…) bash -c …`), and a program or shell string `xargs` reads from its input (`xargs env`, `xargs sh -c`).
- **Another language:** any text given to `fish`, `csh` or `tcsh`, as a string, from a pipe or in a here-document, since Zest reads only bash's language. A script file given to them runs, also as `csh < file`.
- **Too long or too nested:** Zest stops after a fixed amount of work and asks: `it's too long or too nested for Zest to check`. It does so as long as at least one kind is on, whether `unreadable` is or not, since what it didn't get to could be what that kind asks about, so Zest offers no command that turns this question off. A path that goes down thousands of folders and back up by `..` counts too. That takes about 2 seconds at most on a fast machine that isn't busy, and longer on a slow one; Ctrl+C stops it. Text nested more than 4 shell strings deep asks the same, and so does a command that makes so many links that Zest can't follow them all, from about 500 separate `ln` commands or 2,000 names in one, since one of them could lead a write or a deletion elsewhere. Writing thousands of files runs; moving them asks from a few thousand on.
- **A place Zest couldn't look at:** to judge a command, Zest looks at the files and folders it reaches, and waits 2 seconds in all for them; the time Zest itself computes doesn't count. When one doesn't answer, such as a folder on a network drive that is gone, it asks: `Zest couldn't look at every place the command reaches: ~/share/old`. It does so as long as at least one kind is on, whether `unreadable` is or not, since the place could hide what that kind asks about; turning off one kind doesn't end the question, so Zest offers no command for that. With every kind off the command runs. The question names the first such place, and `/review` refuses the command. A command on your allowlist asks too when a path it names doesn't answer. A place that only autopilot's own judgment looks at, such as what a pattern matches, changes nothing for it, since an allowlisted command runs without that judgment anyway. The deny list doesn't look at the disk, so it refuses what it covers as always.
- **A folder macOS asks about:** on a Mac, Zest doesn't open one that only a pattern or a link leads to, since macOS could put a question of its own on the screen before you have seen the command. So `touch ~/*/*/x` asks, and `touch ~/Documents/*/x`, which names the folder, runs, as does a command in a project that is in the folder. These folders are `Desktop`, `Documents` and `Downloads`, iCloud Drive and other cloud folders, what other apps keep in `~/Library`, the photo and music libraries, contacts, calendars and reminders, and each drive under `/Volumes`. Like the question above, this one comes while any kind is on.

## How Zest reads a command

What is found here asks by its own kind. A name or text Zest can't read and `hash -p` are `unreadable`, off until you turn it on. A command too long to follow asks while any kind is on.

**A wrapper's own word.** `timeout`, `flock`, `chroot` and others take a word before the program. When Zest can't read that word, it may be empty or an option, so the words after it are also judged as if it were: `timeout $T 5 rm -rf ~/old` asks.

**Inside shell strings and wrappers.** Zest checks the text of `bash -c '…'`, `sh -c`, `zsh -c`, `dash -c`, `ash -c`, `hush -c`, `ksh -c`, `eval`, `env -S`, `trap`, `compgen -C`, `git submodule foreach`, `git bisect run` and `git rebase -x` against the same list, and so [a command inside a subscript or `PS4`](#a-command-inside-a-value), which the shell runs later. `hash -p` asks, since it gives a program another name. It looks through wrappers: `env`, also as `env -`, `jobs -x`, `nice`, `timeout`, `nohup`, `arch`, `xargs`, `setsid`, `stdbuf`, `caffeinate`, `watch`, `script`, `flock`, `chroot`, `busybox`, `toybox`, `xcrun`, `bundle exec`, `direnv exec`, `systemd-run`, `unshare`, `nsenter`, `strace`, `taskset`, `ionice`, `chrt`, `setarch` and its other names, such as `linux32` and `x86_64`, `npx`, `pnpm exec`, `pipenv run`, `sandbox-exec` and `sshpass`, and zsh's `noglob`, `nocorrect`, `repeat` and `-`. The string `script` or `flock` takes with `-c`, and the words `watch` gives to a shell, are read as shell strings. What holds for a command holds for what it runs: its folder, its input, what `xargs` adds, and the variables and functions the command sets.

**Functions, aliases and traps.** A function or an alias adds a reading and never hides one: after `cd() { builtin cd "$@" && ls; }`, `cd ~` is read as the function and as `cd`. A function defined twice is read each way, unless nothing before the second names it. What a `trap` runs counts wherever it can fire: at the end of the shell for `EXIT`, and from the `trap` on for a signal, `ERR`, `DEBUG` or `RETURN`, also in subshells after `set -E` or `set -T`.

**Options** count however they are spelled: `-t x`, `-tx`, `-ft x`, `--target-directory x`, `--target-directory=x`, or shortened where the program allows it (`git reset --har`). An option that keeps a command from changing anything counts only when no later one takes it back. These are judged as if it weren't there: `git clean -n --no-dry-run`, `git apply --unsafe-paths --stat --apply`, `unzip -l --l`, `xz -t -d` and `node --check --no-check`. GNU tools under their Homebrew names, such as `gfind` or `grm`, are judged as `find` and `rm`.

**Words Zest can read** are a literal, a quoted string, `$HOME` or `${HOME}` anywhere in a word, and `~` at its start or where bash expands it, as in `of=~/.bashrc`. Anything else, such as `$X`, `$(…)` or `{a,b}`, is a word Zest can't read. It asks only where this page says so; in any other command it runs.

**Words that braces make.** A command that moves, copies, links, packs or writes files is also judged by the words the shell makes of `{a,b}` and `{1..3}`, as if they were typed out. So `mv ~/old{,2}` asks because it moves `~/old` away, and `cp x ~/{docs,.zest}/config.toml` because it writes to Zest's own folder, while `mv a{,.bak}` runs in the project. Of a range of more than 256 items, Zest judges only the first, and the word as it stands. Once a word has made more than 256 words, Zest judges the rest by the part before its next brace, so `touch ~/{docs,.zest}/f{1..200}` asks.

**Variables the command sets.** When the same command gives a variable a value Zest can read, the command is judged a second time with that value in place. So `F=~/.zshrc; echo x >> "$F"` and `D=~/.ssh; cd "$D" && echo x > config` ask as they would written out.

- That covers a plain assignment and `+=`, `export`, `declare` and the like, an array, each item of a `for` loop, `printf -v` with only `%s` in its format, `set --`, and the arguments of a function or of `sh -c`.
- It covers `read` from a text of up to 4 KB that the command itself gives it, by `<<<`, a here-document or `echo … |`, also given to the loop, the `{ … }` or the `( … )` around it. A `while read` loop is followed line by line. `-d`, `-n` and `-a` count, and without a name `$REPLY` gets the text. A `read` with `-N`, or with `-u` and another number than 0, isn't followed.
- `$PWD` is the project's folder until the first `cd`.
- When a variable can have one of several values, as after an `if`, Zest tries each, up to eight. With several such variables it tries the first of each together, then the second of each, not every combination.
- The second look only adds what the values show: deleting `"$X"` asks whatever its value. A program is the exception, [below](#a-program-a-variable-names).
- A command can be too long for the second look, such as one with two nested loops over 300 items each. It then asks when it writes to a path whose folder only a variable it sets names, by a redirection, a writer, a `git clone`, a link it makes to such a path or after a `cd` there: `it writes to a path that only a variable names, in a command too long for Zest to follow: "$F"`. That goes for a second variable that takes its value from the first, for the arguments of a function or of `sh -c`, and for a variable whose value holds `..`, wherever it stands in the path. It misses a path that `read` or `xargs` takes from such a variable. A long loop without such a write runs, and so does one that writes to `build/$i.log`.

### A command inside a value

The shell runs the `$(…)` in `a[$(…)]` when arithmetic or a test reads that text, and the one in `PS4` while it traces. Zest judges such a command as if it were written out when it can read the text, by autopilot and the lists. For a subscript that a variable or an argument only holds, that takes something in the same command that evaluates text, such as `$((x))`, `let`, `${a[x]}`, `${s:x}`, `[[ x -eq 1 ]]`, `declare -i` or `unset 'a[x]'`: without it the text is only text, as in ``check 'styles[`btn-${size}`]'``, and runs. An argument of `set`, `read`, `printf` or `test` itself is always judged.

| Zest reads the text from | It doesn't judge the text of |
|---|---|
| an assignment, also with `+=`, `export` or `declare`, and an array `x=(…)` | an array whose items name their place, `x=([0]=…)`, and `${x:=…}` |
| the list of a `for`, `printf -v`, `read` from a here-string, a here-document or a pipe that shows the text | `mapfile`, a file, and the output of `$(…)` |
| the arguments of `set` and of a function in the command | the arguments of `sh -c`, `bash -c` and a script, and a value that only such a text evaluates, as in `export x='a[$(…)]'; bash -c 'echo $((x))'` |

Zest doesn't look for a held value that rarer spellings evaluate: `${!n}`, a `declare -n` name, `builtin declare -i`, `exec {a[x]}>f` and `${x@P}`.

### A program a variable names

`w=/tmp/x; go build -o "$w/tool" . && "$w/tool" -help` is judged as if the program's name were written out, by autopilot, [the ask list](config.md#the-ask-list) and [the deny list](config.md#the-deny-list). So `r=rm; $r -rf ~/old` still asks, now because it deletes outside the project.

| Asks as a name Zest can't read | Is read as if written out |
|---|---|
| A value from `$(…)`, `read`, a `for`, another variable, a sourced file or the environment | `w=/tmp/x`, `export w=/tmp/x`, `readonly w=/tmp/x` |
| A variable the command mentions as set more than once, wherever that is: `w=…` twice, `w+=…`, `((w++))`, `local w=…`, `read w`, `unset "w"` | One set once and otherwise only read, in a function, a loop, `( … )` or `$(…)` after it |
| One beside a command that may set a variable whose name Zest can't read: `read "$x"`, `printf "$o" …`, `eval "$x"`, a sourced file, `declare -n y`, `set -k`, or an option of `read` or `declare` Zest doesn't know | One beside `read -r x`, `export A=b`, `for f in …`, `printf '%s' "$x"`, `set -euo pipefail` or `i=$((i+1))` |
| One set in a function, after `if`, `&&` or `\|\|`, or after the use | `w=/tmp/x && "$w/tool"` |
| `$w/tool` without quotes, when the value has a space or another character than letters, digits and `/_.+=:%-`, or the command sets `IFS`; a pattern, as in `"$w"/to*` | `"$w/tool"`, `"${w}/my tool"` |
| Behind `find -exec`, `fd -x`, `xargs`, or in the text of `sh -c`, `eval` or `trap`; behind another wrapper, a value that starts with `-` or isn't one plain word | `timeout 60 "$w/tool"`, `env A=1 "$w/tool"`, `nohup "$w/tool"` |

`$!` counts as such a value for `wait`: `srv & pid=$!; …; kill $pid; wait $pid` leaves the other variables certain.

Zest looks at the program's name, not at the file: what `go build`, `curl -o` or another command put there runs, as it does when the path is written out.

## Files with secret names in a commit

After a command that ran under autopilot and committed, Zest names the files the commit added whose names suggest secrets, by the names that make [`read`](read.md) ask: `this command committed ".env", whose name suggests secrets; if it holds a secret, take it out of the commit before you push`. It doesn't ask or stop.

- It looks at names only, never at what a file holds.
- It sees commits made with `git commit`, `git cherry-pick` and `git revert`, not those a merge, a pull or a rebase brings in.
- It sees the repository of the folder the command starts in. It misses a commit in another repository or worktree the command goes to, one a background command makes, and one in a repository whose `core.logAllRefUpdates` is off.
- When it can't check, it says why.
