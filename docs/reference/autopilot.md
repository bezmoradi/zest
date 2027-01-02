# Autopilot

Autopilot runs commands without asking. Use it only where you can afford a mistake, or with [`--isolate`](isolation.md).

With autopilot on, every command, edit and [MCP](mcp.md) call runs at once, in your home folder too. Zest doesn't work out what a command would do. `rm -r ~/old`, `git reset --hard`, `curl … | sh` and a change of `~/.zshrc` all run, and nothing asks you first. [Commands](commands.md#autopilot) says how to turn it on and off.

## What still stops it

- **[The deny list](config.md#the-deny-list)** refuses the commands on it.
- **The ask list**, below, asks before the commands on it.
- **[Read-only mode](commands.md#read-only-mode)** refuses every command and every edit.
- **Zest's own settings.** Zest asks before an edit in its own [config or state folder](files.md), a command that names one of these folders, a link that leads into one or `ZEST_HOME`, even only to read, [a `zest` command that changes something](commands.md#zest-commands-that-change-zests-rules), and `zest --config`. For [a command tool](command-tools.md) only what the model fills in counts, so its script may lie there. The `read` and `search` tools can't open these folders at all.
- **A [hook](hooks.md#a-hook-that-asks)** of yours can refuse a call or ask about it.

With `--print` and no terminal nobody can answer. Such a call then doesn't run, the model is told why, and Zest exits 3.

## The ask list

Until you change it, the ask list holds these commands, each with anything that follows:

- `sudo`, `su`, `doas`, `pkexec`, `run0`
- `git push`, `npm publish`, `cargo publish`, `docker push`, `gh release create`
- `terraform apply`, `terraform destroy`, `kubectl delete`
- `rm -rf`, `rm -fr`

Add and remove entries in `/permissions`, or in the shell:

```sh
zest permissions add ask 'psql *'
zest permissions remove ask 'rm -rf *'
zest permissions list
```

`psql *` stands for `psql` with anything after it; without the `*`, only exactly that command asks. Your first change writes the whole list to the config file as [`permissions.ask`](config.md#the-ask-list). `ask = []` there empties it.

[The allowlist](config.md#the-allowlist) wins over the ask list: with `git push *` on both, `git push` runs without a question.

## What the lists match

Both lists look at the words of each command in a call, also after `env`, `sudo` and the like, and inside `sh -c '…'`. They compare word by word, and they don't know what a command means:

| The model runs | With the list above |
|---|---|
| `rm -rf build`, `cd web && rm -rf build` | asks |
| `env X=1 rm -rf build`, `sh -c 'rm -rf build'` | asks |
| `rm -r build`, `rm -r -f build`, `rm -rfv build` | runs: the words differ from `rm -rf` |
| `find . -delete` | runs: it isn't on the list |
| `X=rm; $X -rf build` | runs: the entry is hidden in a variable |
| `make clean`, `python3 tidy.py` | runs, whatever it does inside |

While a list has an entry, a command too long or too deeply nested for Zest to read is refused by the deny list and asked about by the ask list.

## With autopilot off

Zest asks before every command, except one on your allowlist or one you allowed for the session. It also asks before every edit. The lists above still hold, and a prompt for a command on your ask list offers only yes and no.

## What you can take back

[`/undo`](commands.md#undo) takes back changes to the project's files that git doesn't ignore. It doesn't bring back files outside the project, files git ignores, the `.git` folder, or anything sent over the network. In your home folder there is no `/undo` at all. Commit before you turn autopilot on.

After a command commits files whose names suggest secrets, such as `.env`, Zest names them, so you can take them out before you push.

## It is no protection

The lists catch a command that is written out plainly. They stop slips, not a model that looks for a way around them: a script, a variable or another program gets past them. What runs can do anything your account can, such as read your keys or delete your files.

For work you can't afford to lose, turn autopilot off, or start Zest with [`--isolate`](isolation.md). Commands then run in a container that sees only the project folder and has no network. Edits still change your files directly.
