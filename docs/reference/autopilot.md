# What autopilot asks about

[Autopilot](commands.md#autopilot) runs every command, edit and [MCP](mcp.md) call without a prompt, except those on a short list. That section has the list, how to turn autopilot on, and what it doesn't recognize. This page has the details of each entry: look here when a command asked or ran and you want to know why.

To run a command without asking although it is on the list, put it on [the allowlist](config.md#the-allowlist). To be asked for more, use [the ask list](config.md#the-ask-list).

## Deleting outside the project

These count as deleting: `rm`, `rmdir`, `unlink`, `shred -u`, a `find` with `-delete` or one whose `-exec` or `-execdir` runs any of these, the source of `mv`, the sources of `rsync --remove-source-files`, the files that `tar --remove-files` and `zip -m` pack, and the destination of `rsync --delete`. For a `mv`, the prompt says that it moves the path: `autopilot asks: it moves a path Zest can't read: "$f"`.

| Asks | Runs |
|---|---|
| A path that starts with `/` or `~`, outside the project and `/tmp`: `rm -rf ~/old` | A path under `/tmp`, or in the project unless one of the next three sections says otherwise: `rm -rf /tmp/x`, `rm -rf web/cache` |
| A path with `..`, or a relative path after a `cd` that still holds there | A path after a `cd` that has ended, as in `(cd web && npm run build) && rm -rf web/cache` |
| A path Zest can't read, such as `$X` | [The command's own temporary file](#a-commands-own-temporary-files) |
| `rm -rf link/x`, when `link` leads outside the project | `rm link`, which deletes only the link |
| `ln -s ~/old l && rm -rf l/x`: a link the same command makes counts | |
| A deleting `find` with `-L` or `-follow`, and one with `-files0-from` that deletes or runs something | A `find` without them whose starting paths are in the project |
| Paths `xargs` reads from its input, also in `xargs -I% sh -c 'rm %'`, and the names that `zip -m -@` or `tar --remove-files -T` reads from its input or a list | [A list `find` hands straight to `mv`](#moving-files-a-find-lists) |

- A path is judged where it leads, after Zest follows the links in the folders above it. A path that ends in `/` is followed itself too.
- Each path a pattern such as `app/*/x` matches is judged as if it were written out.
- A `find` is judged by the paths it starts at, also after options such as `-E`, `-x` or `-f`. With `-H`, a start that is a link is judged where it leads. A `find` inside another one's `-exec` is judged at each folder the outer one finds.
- A path that a `find` builds, such as `{}/out/x`, is judged at each match, also in a shell string (`sh -c 'rm "{}"/out/x'`). So `find . -name app -exec rm {}/out/x \;` asks when `app/out` leads outside the project.
- A `cd` inside `(…)`, `$(…)`, a stage of a pipeline or a background command ends with it.
- An option that changes the folder counts as a `cd` for that one command: `env -C`, `uv --directory`, `poetry -C`, `git -C` for `git config --file`, and `find -execdir`. That holds for writes to your settings too.

### Moving files a find lists

`find notes -name '*.md' | xargs -I{} mv {} docs/` and `find notes -name '*.md' -print0 | xargs -0 mv -t docs/` run when all of this holds. Zest looks through the folders the `find` starts at to check it.

- Those folders and the target are in the project.
- Nothing the command moves is ignored by git, not even in a folder that can be rebuilt, such as `dist`; belongs to a `.git` folder; or takes the place of an ignored file.
- Only `sort`, `uniq`, `head`, `tail` or a `grep` that drops lines stands between the two. What they drop still counts.

It asks when the `find` follows links, prints something else (`-printf`, `-exec`) or has a word Zest can't read; when the target is a file that exists or is built from the name (`{}.bak`); after a `cd`; and when `xargs` would split a name at a space, a quote or a line break.

### A command's own temporary files

A command may delete the temporary file or folder it made itself, as in `tmp=$(mktemp); trap 'rm -f "$tmp"' EXIT`. The same command must set the variable, once and for certain, in one of these ways:

- from `mktemp` alone, or from one `mktemp` that stands in for another, as in `$(mktemp -d || mktemp -d -t x)`. Zest must be able to read the template and the `-p` folder, and a delete in that folder must be one that runs. `$TMPDIR` and `${TMPDIR:-/tmp}` at their start count as read;
- in one step, as in `local tmp=$(mktemp -d)`, or declared first, as in `local tmp; tmp=$(mktemp -d)`. Such a variable counts only until its function ends, so a `trap … EXIT` set there asks unless it holds the value itself;
- with `export` or `readonly`, which count as a plain assignment. `declare` and `typeset` count as `local` in a function and as a plain assignment outside one.

The variable must stand in double quotes. After a folder from `mktemp -d` a plain name may follow, as in `"$dir/name"`. A `trap` may hold the value in quotes instead, as in `trap "rm -rf '$tmp'" EXIT`. Without the inner quotes it runs only when the path can't hold a space or a pattern: when `TMPDIR` and every word given to `mktemp` have only letters, digits and `/ _ . + - = :`.

It still asks when:

- the command moved something into the file or folder from outside it, with `mv`, `git mv`, `rsync --remove-source-files`, `tar --remove-files` or `zip -m`, since what was moved would be gone for good: `trap 'rm -rf "$tmp"' EXIT; mv .env "$tmp/"; npm test`. The place of the move in the command doesn't matter, nor does a function, a loop, a shell string or a `cd` that hides the name. Copying in or moving out changes nothing, except that a delete deeper in a copied folder asks when a copied link could lead it elsewhere;
- something else in the command can set the variable: another assignment, `read`, a loop, `eval`, a sourced file, a `local -n` whose target Zest can't read, or the shell itself, as for `PWD`, `OPTARG` or `_`;
- the assignment may not have run, as after `test -e a &&`, or the `trap` is set before the `mktemp`;
- an option comes with the declaration, as in `local -r tmp=$(mktemp)`, or `local` stands outside a function;
- text that `sh`, `dash`, `ash`, `hush` or `ksh` reads uses `declare` or `typeset`, or `local` in `ksh`, since such a shell may not know the word;
- what follows can lead elsewhere: `"$dir/../x"`, `"$dir"/*`, `"$dir/"`, or a name that also exists directly under `/`.

## Deleting the project's `.git` folder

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

A clone such as `vendor/lib` asks, since [`/undo`](commands.md#undo) can't bring its history back.

| Asks | Runs |
|---|---|
| `rm -r`, a deleting `find`, `rsync --delete` or `--remove-source-files` | `mv`, since a move keeps the repository |
| A repository deeper inside the deleted folder | One inside a folder that can be rebuilt, such as `node_modules`, or under `/tmp` |
| One whose `.git` is a file, as in a submodule or a linked worktree | One file in it by name: `rm -f vendor/lib/.git/config` |
| Only its `.git`, or a folder in that | A `find` whose tests can't match its `.git`: `find vendor -name '*.o' -delete` |
| `rsync --delete --exclude .git` with a filter, an `--include` or `--delete-excluded` | `rsync --delete --exclude .git` alone, and `-n` or `--dry-run` |

## Deleting what git ignores

Deleting a file or folder of the project that git ignores, such as `.env` or a data folder, asks, since [`/undo`](commands.md#undo) can't bring it back. That holds for `rm`, `rmdir`, `unlink`, `shred -u`, a deleting `find` and `rsync --delete`.

**What runs although git ignores it,** since it can be made again:

- these folders and what is in them: `node_modules`, `bower_components`, `dist`, `build`, `out`, `target`, `coverage`, `htmlcov`, `.next`, `.nuxt`, `.output`, `.svelte-kit`, `.turbo`, `.vite`, `.parcel-cache`, `.cache`, `.angular`, `.nyc_output`, `__pycache__`, `.pytest_cache`, `.mypy_cache`, `.ruff_cache`, `.tox`, `.venv`, `venv`, `.gradle`, `.terraform`, `.dart_tool`, `DerivedData` and every folder whose name ends in `.egg-info`;
- these files, when the command deletes them with the folder they are in or through a `find`, as in `find . -name '*.pyc' -delete`: `.DS_Store`, `Thumbs.db`, `*.pyc`, `*.pyo`, `*.class`, `*.o`, `*.tsbuildinfo` and `.eslintcache`.

**Which paths Zest judges:**

- the ones the command names;
- the ones a pattern matches, read as bash reads it, with `[!a]`, `[[:alpha:]]` and the `dotglob`, `globstar`, `nocaseglob` and `GLOBIGNORE` settings the command makes. The prompt names one: `logs/*.log, which matches logs/a.log`;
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

Git runs hooks, and its config can point it at other hooks or programs (`core.hooksPath`, `core.fsmonitor`). So these ask, by the edit tool or by any writer listed under [Writing to your settings](#writing-to-your-settings), in any letter case and through links:

- a file in the `hooks` folder of a `.git` folder;
- a `.git` folder's `config` or `config.worktree`;
- replacing a `.git` itself.

| Asks | Runs |
|---|---|
| `git config` that changes a setting: a key with a value, `set`, `unset`, `edit`, `rename-section`, `remove-section`, `--add`, `--replace-all`, `--unset`, `--unset-all`, `--rename-section`, `--remove-section`, `-e`; also as `git -C . config`, with `--global`, `--system` or `--worktree` | `git config` that reads: `git config <key>`, `get`, `list`, `--get`, `--get-all`, `--get-regexp`, `--list` |
| `git config --file .git/config a.b c` or `-f ~/.gitconfig a.b c`, judged as a write to that file | `git config --file own.cfg a.b c` |
| `git config branch.$B.remote`, since a variable without quotes could add a second word, the value to set | `git config "branch.$B.remote"` and `git config --get "remote.$R.url"` |
| `git init` and `git clone` with `--template`, `git clone` with `-c` or `--config` | `git -c key=value`, unless the key names [a program git would run](#git-work) |
| | A write to any other file in `.git`, such as `.git/description`, and to other [protected paths](config.md#protected-paths), such as `Makefile` or `.github/workflows/` |

## Edits of secret-looking and read-only files

- An edit with the edit tool of a file with [a secret-looking name](read.md#when-it-asks) asks, such as `.env`, `id_rsa` or `server.pem`, in any letter case. So does one of `.env.example`, `.env.sample` or `.env.template`, which only a read or search leaves out. Zest doesn't read the file before you approve, so the model can't learn what it holds from whether `old_text` matched. A shell command that writes such a file isn't checked.
- An edit with the edit tool of a file nobody has write permission for asks, in the project or outside it, also through a link. The edit tool replaces the file where a shell write would fail. The prompt says `autopilot asks: an edit of a read-only file, which the edit replaces anyway`.
- When both hold, the prompt names both: `autopilot asks: an edit of a secret-looking file: .env; a read-only file, which the edit replaces anyway`.

## Git work

| Command | Asks | Runs |
|---|---|---|
| `git push` | always, also as `git -C . push` or `git --git-dir="$D" push`, and `git send-pack`, `git subtree push` and `git lfs push` | `git subtree pull`, `git lfs pull` |
| `git reset` | `--hard` | anything else |
| `git clean` | without `-n` or `--dry-run` | with one of them |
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
- in place of the word after `git subtree` or `git lfs`, as in `git lfs $X`.

**Words `xargs` adds** count like words you wrote when the command line shows them: from `echo` or `printf` with plain words, or from a here-document or here-string of up to 4 KiB. With `-I` each line makes a command of its own, and with `-n1` each word. One Zest can't see counts as an operand, such as a branch or a file.

| Asks | Runs |
|---|---|
| `echo --hard \| xargs git reset` | `echo main \| xargs git branch -d` |
| `xargs git branch -D`, for its own `-D` | `git branch --merged \| xargs git branch -d` |
| A subcommand or an option from `xargs`: `xargs git`, `xargs -I% git %`, `git branch -%` | |

A letter in an option's value isn't an option: `git clean -fdx -e.env` asks.

## Writing to your settings

A write asks when it goes to a file or folder in your home folder whose name there starts with a dot, such as `~/.bashrc`, `~/.zshrc`, `~/.gitconfig` and anything in `~/.ssh` or `~/.config`. Zest's own config and state folders are such folders too, unless `ZEST_HOME`, `XDG_CONFIG_HOME` or `XDG_STATE_HOME` [moves them](files.md); a write there [asks wherever they are](commands.md#zest-commands-that-change-zests-rules).

### Which commands count as writers

| Kind | What counts as written |
|---|---|
| Redirections | the file after `>`, `>>`, `&>` or `>&` |
| Copying and linking | the destination of `cp`, `mv`, `install`, `ln`, `link`, `rsync` and `scp`, when it is on this computer, also given with `-t` or `--target-directory`, and every folder `install -d` makes |
| Plain writers | the files of `tee`, `truncate`, `touch`, `dd of=`, `sort -o`, `shuf -o`, `base64 -o`, `openssl -out` and `-keyout`, and `sponge`; the second file of `uniq` and `xxd`; the file `script` records to, also with `-O`, `-I`, `-B` or `-T`; the `-o` file of `strace` and `time` |
| Databases | the file `sqlite3` opens, also as a `file:` address, unless `-readonly` or statements that only read come with it, such as `select …` or `.schema`; the file that `.backup`, `.save`, `.clone`, `.output`, `.once`, `.log` or `.excel` names |
| Editors | the files of `sed -i`, macOS `sed -I`, `perl -i`, `ruby -i`, `gawk -i inplace`, `ed` and `ex`, and of `vim`, `nvim` or `vi` with commands to run (`-c`, `--cmd`, `+cmd`, `-S`, `-s`, `-es`) |
| Formatters and converters | the files `black`, `shfmt -w` and the like rewrite, the `--output-file` of `ruff`, and the files `dos2unix` converts, with `-n` the second of each pair, not the one it only reads |
| Patches | the file `patch` is given, its `-o` and `-r` files and the folder it works in, also with `-d`; the `--directory` of `git apply --unsafe-paths` |
| Git output | `--output`, and the `-o` of `git archive` and `git format-patch` |
| Downloads | what `curl` saves with `-o`, `-O`, `--output` or `--output-dir`, and `wget`, also with `-O`, `--output-document` or `-P`; their cookie, header and log files (`curl -c`, `-D`, `--trace`, `--stderr`, `wget -o`, `-a`, `--save-cookies` and the like) |
| Copying and archiving on macOS | the destination of `ditto` and of `pax -rw`, the folder `ditto -x` unpacks into, the archive `ditto -c` writes, and the folder `cpio -p` copies into |
| Archives | the folder `tar` or `bsdtar` unpacks into, also with `-C`, `--directory` or `--one-top-level`, and `unzip`, also with `-d`; the folder `pax -r` and `cpio -i` unpack in and the members they name, and the archive `pax -w -f` and `cpio -o -O` write |
| Zip archives | the archive `zip` makes, or the `-O` or `--output-file` one instead, and its `-lf` log, with the `.zip` or `.log` that `zip` adds to a name without a dot |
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
| `ln ~/.bashrc bl; echo x >> bl`: a link the same command makes with `ln`, `link` or `cp -s` or `-l` counts, in any letter case, and also after the command moves it or copies it as a link (`mv bl b2; echo x >> b2`, `cp -P`) | A link inside a folder that the command moves or copies isn't followed at its new place |
| `tar -xf dots.tar -C ~ .zshrc`, which names the file | `tar -xf dots.tar -C ~`, `unzip dots.zip -d ~` and `patch -d ~ < x.diff`: **Zest doesn't look into an archive or a patch** |
| `~/.ssh/$X`, `"$HOME/.config/$F"`, `~/.zsh{rc,env}`: the start already lies in your settings | `~/$X`, unless the command itself gives `X` a value Zest can read |
| `cd ~/.ssh; echo x > "$F"` | |
| `cd ~ && cd .ssh` and a relative write there | |
| `find ~/.config -name '*.toml' -exec sed -i … {} +`, or one that starts at your home folder or above it | the same `-name '*.toml'` in the project |
| `grep -rl old ~/.config \| xargs sed -i …`, also with a loop | `grep -rl old src/ \| xargs sed -i …` with no repository in `src`; [one that can reach `.git` asks](#changing-files-inside-a-git-folder) |
| a writing `find -L` in the project that meets a link to your settings | |

- When only the start of a path can be read, the prompt says `autopilot asks: it may write to a settings file in your home folder, whose name Zest can't read: ~/.ssh/$X`. The same goes for `.git/hooks/$H` and Zest's own folders.
- A path that starts with `~` or `$HOME` counts as in your home folder also after the command changes `HOME`. The prompt then says that it may write there.
- A `cd` to a relative folder counts from each folder before it. A relative write after more folder changes than Zest can follow asks: `it changes folder too many times to follow`.
- Each file a pattern matches is judged as if it were written out. For the sources of `cp`, `mv`, `install`, `ln`, `link` or `rsync` that happens when the pattern itself would ask: `cp template/.* .` runs when `template` holds no `.git`, and asks when nothing matches or when `-r` could take the folder above along.
- Copying what a folder holds, as in `cp -r template/. .`, `cp -r template/ .`, `cp -rT template .`, `rsync -a template/ .`, `ditto template .` or `cd template && pax -rw . ..`, is judged by the names at the top of that folder that start with a dot, except those `rsync` is told to exclude. When Zest can't look into the folder, as when the same command makes it, it asks as `template/.*` would. So does `cpio -p` or `pax -rw` with names from its input: `find template | cpio -pdm ~` asks.
- Listing or checking writes nothing: `pax -f`, `cpio -it`, `plutil -p`, `-lint`, `-extract … raw` and `-o -`, `gpg -o -`, `zip -sf` and `zip -` run.

### Compressors

A compressor is judged by the name it writes, not only by the one it is given. That covers `gzip`, `bzip2`, `xz`, `lzma`, `pigz`, `compress`, `zstd`, `zstdmt`, `lz4`, `brotli` and their unpackers, such as `gunzip`.

| Command | Writes |
|---|---|
| `gunzip -k ~/.zshrc.gz` | `~/.zshrc` |
| `gunzip .git/config.gz` | `.git/config` |
| `gzip -k ~/.zshrc` | `~/.zshrc.gz` |
| `gunzip x.tgz` | `x.tar` |

- Without `-k` the file it is given counts too, since it is removed. `zstd`, `lz4` and `brotli` remove it only with `--rm`.
- The file after `zstd -o` or `brotli -o`, the folder after `--output-dir-flat` and the second name `lz4` takes count as written. Files that `xz --files` or `zstd --filelist` reads from a list aren't seen.
- With `-N`, or a suffix after `-S` that Zest can't read, the name can't be known. It then asks when the file lands in your home folder itself, in your settings or in a folder the rule on [git hooks](#git-hooks-and-git-config) protects.
- `-c`, `-l` and `-t` write no file.
- With `-r`, your home folder or a folder above it asks, and so does a folder with a `.git` directly in it.

## Changing files inside a `.git` folder

A command that changes the files a search finds can break a repository, and [`/undo`](commands.md#undo) can't bring that back. It asks when the search can reach the project's `.git`, that of a repository deeper inside, or the `.git` file of a linked worktree or a submodule: `autopilot asks: it can change files inside a .git folder: .git`. Zest looks through the folder and asks only when a file in `.git` passes the tests.

| Asks | Runs |
|---|---|
| `find . -type f -exec sed -i … {} +`, also with `-execdir` or `xargs` | `find . -name '*.go' …`, `find . -type f -not -path '*/.git/*' …`, `find . -name .git -prune -o -type f …` |
| `grep -rl old . \| xargs sed -i …` | `grep -rl --include='*.go' …`, `grep -rl --exclude-dir=.git …`, a list `grep -v '/\.git/'` filters before `xargs` |
| `sed -i … $(grep -rl old .)`, also with backticks, a variable or an array: `files=$(grep -rl old .); sed -i … $files` | `grep -rl old src/` and `find src -type f …` with no repository in `src`; `git grep -l old`, which never lists `.git` |
| `rg -l old` with `--hidden`, `-.` or `-uu` | `rg -l old`, which skips `.git`, or one of those with `-g '!.git'` |
| A search that starts at `.git` or in it: `rg -l old .git`, `grep -l old .git/HEAD`, `find .git/refs -type f` | A repository in a folder that can be rebuilt, such as `node_modules` |
| `find . -type f \| while read -r f; do sed -i … "$f"; done`, also as a `for` loop over `$(find …)`, with `mapfile`, a function or a shell string that takes the names as `$1` or `"$@"` | |
| A `find` with `-L` or `-follow` that meets a link to a `.git` | |

- These programs count as `sed -i` does: `dos2unix`, `gzip`, `bzip2`, `xz`, `black`, `isort`, `ruff`, `autopep8 -i`, `yapf -i`, `clang-format -i`, `shfmt -w`, `ruby -i`, `gawk -i inplace`, `ed`, `ex` and `sponge`. `gofmt -w` and `prettier --write` don't, since they leave the files in `.git` alone.
- When the folder is too large to look through, it asks and says so.
- Zest doesn't follow a list that goes through a file, as in `sed -i … $(cat list.txt)`, or one that `echo` prints into `xargs`.

## Downloads and programs Zest can't see

**A shell** asks when it reads its script from a pipe (`curl … | sh`), a here-document or `>(…)` (`curl … | tee >(bash)`), when its shell string holds downloaded words (`curl … | xargs -I% sh -c 'echo %'`), and when Zest can't read which script it runs: `bash <(…)`, `bash $X`, `source <(…)`, `. "$X/env.sh"`.

**An interpreter** asks when Zest can't see its program. That covers `python`, `node`, `perl`, `ruby`, `php`, `deno`, `bun`, `pipx` and `osascript`, also with a version in the name, such as `python3`, or behind `uv run` or `poetry run`.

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

| Tool | Asks | Runs |
|---|---|---|
| `terraform`, `tofu` | `apply`, `destroy` | the rest |
| `kubectl` | every other command, also `exec`, since what it runs can change anything | `get`, `describe`, `logs`, `diff`, `rollout status`, `config`, `port-forward` and the like, and one with `--dry-run` (given twice, the last counts) |
| `helm` | every other command, also installing a plugin, which downloads a program | `list`, `status`, `template`, `lint`, `repo` and the like, and one with `--dry-run` |
| `gh` | every other command, also `gh codespace ports visibility`, which can open a port to everyone, an extension's own command, and `gh extension exec`, `install` and `upgrade` | `list`, `view`, `status`, `diff`, `checks`, `watch`, `download`, `clone`, `checkout`, `gh search`, `gh auth`, `gh config` and the like |
| `gh api` | anything else, and one with an option Zest doesn't know | a `GET`, or a `graphql` query whose text Zest can read and that holds no `mutation` |
| `aws`, `gcloud`, `az` | commands that delete: `aws s3 rm`, `aws s3 sync --delete`, `aws ec2 terminate-instances`, `gcloud compute instances delete`, `az group delete`, `az rest --method delete`; and those that move something out of a bucket: `aws s3 mv s3://… .` | **the rest, also those that create or change** |
| Other cloud tools, such as `gsutil`, `eksctl` or `pulumi` | only when they are on your [ask list](config.md#the-ask-list) | everything |

- A command that ends with `--help` runs, as does a `gcloud` or `az` command with `--help` anywhere, unless a help flag is also set to something else, as in `--help=false`.
- One whose subcommand Zest can't read for certain asks: `kubectl $VERB`, `gcloud compute instances $VERB`, one with a `--` or an option Zest doesn't know before it, or one where a pattern or brace list may stand for it, as in `gcloud projects {delete,my-project}`.
- For `gcloud` and `az`, a variable that is only a name or a value doesn't ask, as in `gcloud storage rsync "$DIR" "gs://$BUCKET"`.

## Disks

`mkfs` asks, and so does `dd` writing to a device under `/dev/`, other than `/dev/null`, `/dev/stdout` and `/dev/stderr`.

## Commands Zest can't read or check

- **Can't read:** a command that doesn't parse, one whose program name Zest can't read (`$CMD foo`), a `bash -c` string, `eval` or `trap` text Zest can't read, and a program or shell string `xargs` reads from its input (`xargs env`, `xargs sh -c`).
- **Another language:** any text given to `fish`, `csh` or `tcsh`, as a string, from a pipe or in a here-document, since Zest reads only bash's language. A script file given to them runs, also as `csh < file`.
- **Too long or too nested:** Zest stops after a fixed amount of work and asks: `it's too long or too nested for Zest to check`. That takes about 2 seconds at most on a fast machine that isn't busy, and longer on a slow one; Ctrl+C stops it. Text nested more than 4 shell strings deep asks too.

## How Zest reads a command

**Inside shell strings and wrappers.** Zest checks the text of `bash -c '…'`, `sh -c`, `zsh -c`, `dash -c`, `ash -c`, `hush -c`, `ksh -c`, `eval`, `env -S`, `trap`, `git submodule foreach`, `git bisect run` and `git rebase -x` against the same list. It looks through wrappers: `env`, also as `env -`, `nice`, `timeout`, `nohup`, `arch`, `xargs`, `setsid`, `stdbuf`, `caffeinate`, `watch`, `script`, `flock`, `chroot`, `busybox`, `toybox`, `xcrun`, `bundle exec`, `direnv exec`, `systemd-run`, `unshare`, `nsenter`, `strace`, `sandbox-exec` and `sshpass`, and zsh's `noglob`, `nocorrect`, `repeat` and `-`. The string `script` or `flock` takes with `-c`, and the words `watch` gives to a shell, are read as shell strings. What holds for a command holds for what it runs: its folder, its input, what `xargs` adds, and the variables and functions the command sets.

**Functions, aliases and traps.** A function or an alias adds a reading and never hides one: after `cd() { builtin cd "$@" && ls; }`, `cd ~` is read as the function and as `cd`. A function defined twice is read each way, unless nothing before the second names it. What a `trap` runs counts wherever it can fire: at the end of the shell for `EXIT`, and from the `trap` on for a signal, `ERR`, `DEBUG` or `RETURN`, also in subshells after `set -E` or `set -T`.

**Options** count however they are spelled: `-t x`, `-tx`, `-ft x`, `--target-directory x`, `--target-directory=x`, or shortened where the program allows it (`git reset --har`). An option that keeps a command from changing anything counts only when no later one takes it back. These are judged as if it weren't there: `git clean -n --no-dry-run`, `git apply --unsafe-paths --stat --apply`, `unzip -l --l`, `xz -t -d` and `node --check --no-check`. GNU tools under their Homebrew names, such as `gfind` or `grm`, are judged as `find` and `rm`.

**Words Zest can read** are a literal, a quoted string, `$HOME` or `${HOME}` anywhere in a word, and `~` at its start or where bash expands it, as in `of=~/.bashrc`. Anything else, such as `$X`, `$(…)` or `{a,b}`, is a word Zest can't read. It asks only where this page says so; in any other command it runs.

**Variables the command sets.** When the same command gives a variable a value Zest can read, the command is judged a second time with that value in place. So `F=~/.zshrc; echo x >> "$F"` and `D=~/.ssh; cd "$D" && echo x > config` ask as they would written out.

- That covers a plain assignment and `+=`, `export`, `declare` and the like, an array, each item of a `for` loop, `printf -v` with only `%s` in its format, `set --`, and the arguments of a function or of `sh -c`.
- It covers `read` from a text of up to 4 KB that the command itself gives it, by `<<<`, a here-document or `echo … |`, also given to the loop, the `{ … }` or the `( … )` around it. A `while read` loop is followed line by line. `-d`, `-n` and `-a` count, and without a name `$REPLY` gets the text. A `read` with `-N`, or with `-u` and another number than 0, isn't followed.
- `$PWD` is the project's folder until the first `cd`.
- When a variable can have one of several values, as after an `if`, Zest tries each, up to eight. With several such variables it tries the first of each together, then the second of each, not every combination.
- The second look only adds what the values show: deleting `"$X"` or running a program named `$CMD` asks whatever its value.
- A command can be too long for the second look, such as one with two nested loops over 300 items each. It then asks when it writes to a path whose folder only a variable it sets names, by a redirection, a writer, a `git clone`, a link it makes to such a path or after a `cd` there: `it writes to a path that only a variable names, in a command too long for Zest to follow: "$F"`. That goes for a second variable that takes its value from the first, for the arguments of a function or of `sh -c`, and for a variable whose value holds `..`, wherever it stands in the path. It misses a path that `read` or `xargs` takes from such a variable. A long loop without such a write runs, and so does one that writes to `build/$i.log`.

## Files with secret names in a commit

After a command that ran under autopilot and committed, Zest names the files the commit added whose names suggest secrets, by the names that make [`read`](read.md) ask: `this command committed ".env", whose name suggests secrets; if it holds a secret, take it out of the commit before you push`. It doesn't ask or stop.

- It looks at names only, never at what a file holds.
- It sees commits made with `git commit`, `git cherry-pick` and `git revert`, not those a merge, a pull or a rebase brings in.
- It sees the repository of the folder the command starts in. It misses a commit in another repository or worktree the command goes to, one a background command makes, and one in a repository whose `core.logAllRefUpdates` is off.
- When it can't check, it says why.
