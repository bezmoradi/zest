# Zest in a pipeline

How to run Zest in CI, where nobody can answer its questions. The script works in any CI that has a shell; the workflow around it is for GitHub Actions. Every flag and key named here is explained in [Commands](../reference/commands.md) and [The config file](../reference/config.md).

## A first run

Save this as `ci/zest.sh`. It compares the README with the code, can change nothing, and prints the answer:

```sh
#!/bin/sh
set -eu
umask 077
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export ZEST_HOME="$work/home"

cat >"$work/zest.toml" <<'EOF'
schema_version = 1

[provider.anthropic]
key_source = "env"

[agent]
max_turns = 40
max_tool_calls = 100
max_run_cost_usd = 2

[web]
enabled = false
EOF

zest config check --config "$work/zest.toml" >&2
zest key status --config "$work/zest.toml" >&2
zest --config "$work/zest.toml" --read-only --print \
  "Compare README.md with the files in this repository. List each statement in it that is wrong, and the file that shows it." </dev/null
```

Store your API key as a secret named `ANTHROPIC_API_KEY`, then run the script from a workflow, such as `.github/workflows/zest.yml`:

```yaml
name: Zest
on: workflow_dispatch
permissions:
  contents: read
jobs:
  zest:
    runs-on: ubuntu-latest
    timeout-minutes: 15
    steps:
      - uses: actions/checkout@v7
        with:
          persist-credentials: false
      - name: Install Zest
        run: |
          curl -fsSL https://github.com/bezmoradi/zest/releases/latest/download/install.sh | sh
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"
      - name: Run Zest
        run: sh ci/zest.sh
        env:
          ANTHROPIC_API_KEY: ${{ secrets.ANTHROPIC_API_KEY }}
```

In another CI, do the same three things: check out the code, [install Zest](install.md), and run the script with the key in its environment. To get the same Zest every time, install [a fixed version](install.md) instead of `latest`.

What the script does, and why:

- **Its own config file.** Zest never reads a config file from the project. `--config` names the one for this run, so a config file left on the machine doesn't count. Keep it outside the checkout: [`--isolate`](#let-it-run-commands) refuses one inside it.
- **Its own `ZEST_HOME`,** deleted at the end. Zest saves each session there, with the prompt, the answer and the output of every command. On a machine that lives on after the job, those would pile up in the home folder. `ZEST_HOME` must be outside the checkout too, and `HOME` must still be set.
- **`</dev/null`,** since Zest otherwise waits up to 3 seconds for text on standard input. To give it text, pipe it in: `git diff | zest --print "write a commit message"`.
- **Flags before the prompt.** A flag after it is refused with exit code 2.

## The key

Give Zest the key in the provider's variable:

| Provider | Variable |
|---|---|
| Anthropic | `ANTHROPIC_API_KEY` |
| OpenAI | `OPENAI_API_KEY` |
| Google Gemini | `GEMINI_API_KEY` |
| Others | [The API key](../reference/keys.md) |

For another provider than Anthropic, add `[provider]` with `name = "openai"` to the config file, and write `[provider.openai]` for `[provider.anthropic]`.

There is no flag for the key, since other programs can read a command line. A key file is worse than the variable here: it stays on the machine after the job. Without `key_source = "env"`, a key file left there would also win over your variable.

Zest keeps its provider keys out of the environment of the commands it runs. Your job's other secrets, such as `GITHUB_TOKEN`, do reach those commands. So give the step only the variables it needs. [The API key](../reference/keys.md#the-key-file-is-plain-text) says what a command can still read.

## Let it run commands

Without a terminal, a call that needs approval doesn't run. The model is told, goes on without it, and Zest exits with [code 3](#exit-codes). Reading and searching the project's files needs no approval, except files with names that look secret, such as `.env`. For the rest, choose the smallest of these that does the job:

| What the job needs | Use | What to know |
|---|---|---|
| Read and explain | `--read-only` | No command, edit, MCP tool or hook runs. A refused one doesn't change the exit code. |
| A few known commands | [`permissions.allow`](../reference/config.md#the-allowlist) in the config file | Everything else is denied. A command such as `npm test` runs the project's own code. |
| Any command, but contained | [`--isolate`](../reference/isolation.md) | Each command runs in a Docker or Podman container with only the checkout, no network and none of your variables. It can change the checkout. Edits still need approval, and MCP is off. |
| Commands and edits | `--autopilot` | Runs nearly everything as the job's user. |

An allowlist looks like this. The first entry allows exactly that command, the second any command that starts with those words:

```toml
[permissions]
allow = [
  ["npm", "test"],
  { prefix = ["ls"] },
]
```

**Autopilot is a guard against mistakes, not a sandbox.** It still stops at [a short list](../reference/commands.md#what-autopilot-still-asks-for), such as `git push` or `sudo`, and in a pipeline such a call is denied. But it judges a command by its text, not by what the programs it starts do. Use it only on code and prompts you control. With `--isolate --autopilot`, commands stay in the container and edits run too.

**Allowlisted `git` commands and `actions/checkout`.** Zest runs an allowlisted `git` command only when the repository's git config holds [nothing but harmless keys](../reference/config.md#allowlisted-git-commands). So keep `persist-credentials: false`, as in the workflow above: without it, `actions/checkout` leaves settings there that lead to its token, and the command is denied.

## Limits

A run has no limit unless you set one:

- **Replies, tool calls and cost:** `max_turns`, `max_tool_calls` and `max_run_cost_usd` under `[agent]`. At a limit, Zest asks for a short summary and exits with code 4. That summary, and the reply that passed the cost limit, can take the cost [above it](../reference/config.md#the-limits-of-a-run).
- **One command:** `timeout_seconds` under `[shell]`, 120 by default. The run goes on after it.
- **The whole run:** your CI's own limit, such as `timeout-minutes`, or `timeout 15m zest …`. `timeout` stops Zest with SIGTERM: Zest stops its running command and ends, and `timeout` itself exits with 124.

## Output

The answer goes to stdout. Everything else goes to stderr: notices, each action with its result, and why a call was denied. So `zest … >answer.md` holds only the answer.

`--output jsonl` writes the whole run to stdout instead, one JSON object per line, in [a stable format](../reference/jsonl.md). For example, a call that your [deny list](../reference/config.md#the-deny-list) or a [hook](../reference/hooks.md) blocked doesn't change the exit code. For a prompt, this lists every blocked call:

```sh
zest --config "$work/zest.toml" --output jsonl --print "Fix the failing test" </dev/null >"$work/run.jsonl"
jq -r 'select(.type == "decision" and .allowed == false) | "\(.source): \(.detail)"' "$work/run.jsonl"
```

A [`/review`](../reference/review.md#with---print) or an [`/agent`](../reference/agent.md#with---print) run writes no `decision` records: there, stderr names each blocked call. A call of an agent that nobody could approve makes the exit code 3, and so does one a review refused, except by the deny list.

Under `set -e` the script ends at the first line when Zest exits with another code than 0. [The next section](#exit-codes) shows how to go on.

## Exit codes

Code 0 means that the run ended normally, not that the task succeeded. The [reference](../reference/commands.md#exit-codes) has the full meaning of each code.

| Code | In short | What the pipeline should do |
|---|---|---|
| 0 | The run ended normally | Go on. Read the answer, or the JSON Lines, when the next step depends on it. |
| 1 | An error, such as a refused key or a lost connection | Fail. A retry can help after a connection error; edits made before it stay. |
| 2 | Wrong flags, config or setup, such as no key | Fail and fix the setup. A retry gives the same result. |
| 3 | A call needed approval and didn't run | Treat the answer as incomplete. stderr says `denied (no-approval-channel)`, or `denied (review)` in a `/review`, and why; allow that call, or accept the answer without it. |
| 4 | A limit stopped the run, or it repeated the same call | Raise the limit, or make the task smaller. The work is unfinished. |
| 5 | The model refused, or the conversation grew too long | Change the task or make it smaller. |
| 6 | `/review` found a serious problem | Block the merge and show the report. |
| 130 | Stopped by a signal | Nothing: the job was cancelled. |
| 141 | The reader of a command such as `zest config show` closed early | Nothing: a run never ends with it. |

To accept some codes and fail on the others:

```sh
code=0
zest --config "$work/zest.toml" --print "Explain the last test run" <test.log || code=$?
case $code in
0 | 3) ;;
*) exit "$code" ;;
esac
```

## Review a pull request

`zest --print "/review"` [reviews](../reference/review.md#with---print) what the branch changes against main, prints the report on stdout, and exits with code 6 when a serious finding holds. In the script, replace the last command with:

```sh
zest --config "$work/zest.toml" --read-only --print "/review" </dev/null
```

Two things in the job must be right:

- **The full history.** Zest compares with your clone's copy of main and never fetches it. With `actions/checkout`, set `fetch-depth: 0`. Elsewhere, run `git fetch --unshallow origin main:refs/remotes/origin/main`. Without main, Zest exits with code 2 and names the command to run. For a pull request into another branch, name that branch first: `git remote set-head origin <branch>`.
- **Run it before any build step.** `/review` reviews the branch's commits and the uncommitted work as one change, so a file that a build changes, or leaves without git ignoring it, becomes part of what is reviewed. The line on stderr that starts with ``zest: `/review` starts`` says what that is, such as `the change against origin/main`.

**Keep `--read-only`** unless you trust everyone who can open a pull request. With it, the reviewer runs no commands, so it can't run your tests. Without it, its commands [run without asking](../reference/review.md#commands-run-without-asking), so the pull request's code can run in the job, with every secret and token the job holds. Text you pipe in, such as the pull request's description, only says where to start; it can't choose what is reviewed. To run the tests on code you don't trust, use [`--isolate`](../reference/isolation.md). The cost limit covers the whole review; the other two count for each of its agents.

## Check the setup first

These send no prompt, so they cost nothing, and they fail before the run does:

| Command | Exits with |
|---|---|
| `zest config check --config <file>` | 2 when the file has a mistake, such as an unknown key. It only warns about a model the provider doesn't list. |
| `zest key status --config <file>` | 2 when there is no key. It doesn't try the key. |
| `zest mcp list --config <file>` | 1 when an [MCP server](../reference/mcp.md) doesn't start. |

Use the last one whenever the config file has MCP servers: a run goes on without a server that is off, and its exit code doesn't change.

## Pull requests from people you don't trust

Whoever writes the pull request writes what the model reads: the code, its `AGENTS.md`, its skills. Any of it can tell the model to do something else. The safe setting is that of the first script: `--read-only`, web access off, a config file from outside the checkout, and no `--autopilot`. In such a run:

- **It can read** every file in the checkout, except those with names that look secret, and nothing outside it. What it reads goes to the provider. So put no secrets into the checkout before the run.
- **It can reach** only the provider. With web access on, a page address that the model picks could carry text out.
- **It runs no commands,** edits nothing and calls no MCP tool.
- **Its answer isn't trusted either.** The code can talk the model into a good review. Don't run the answer as a script, and don't merge on exit code 0 alone.

`--autopilot` weakens this even with `--read-only`: the model may then read files outside the checkout.

Allowing a command such as `npm test` runs the pull request's code as your job, where it can read the key from Zest's own process. If you need commands, use `--isolate`, and don't run anything from that checkout afterwards in a step that holds secrets.

**Keep the key away from code you don't trust.** A pull request can change `ci/zest.sh` like any other file, and a job that runs the changed script with your key gives the key away. GitHub [gives no secrets](https://docs.github.com/en/actions/how-tos/write-workflows/choose-what-workflows-do/use-secrets) to a `pull_request` workflow that a fork starts, so Zest exits there with 2, `no API key found`. Don't work around that with `pull_request_target` and a checkout of the fork's code: GitHub [warns against it](https://docs.github.com/en/actions/reference/security/secure-use#mitigating-the-risks-of-untrusted-code-checkout).
