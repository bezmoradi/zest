# Mechanism register

Every harness mechanism in Zest is listed here: each check, limit or helper that Zest adds around the model. The register says why each one exists and what would make it unnecessary, so a mechanism can be removed when its reason goes away instead of staying forever.

## Kinds

- **model:** it makes up for something today's models do badly. It is the most likely to expire, and it is re-checked by an eval run with the mechanism switched off (see [evals.md](evals.md)).
- **world:** it guards against something that doesn't depend on the model: crashes, attackers, the operating system, money, the API's rules, or the user's right to decide what runs on their machine. Its goal lasts, but the mechanism can be replaced. It is re-checked by asking whether its goal is now met another way.

The **expiry signal** is a guess about what would make the mechanism unnecessary, not a plan. "Where it lives" names packages under `internal/core/` (`agent`, `permission`, `session`) or `internal/adapters/` (the rest).

| Mechanism | Kind | Goal | Why it exists today | Expiry signal | Re-check | Where it lives |
|---|---|---|---|---|---|---|
| Ask before each tool call (PRM-01, PRM-02) | world | The user decides what runs on their machine | On the host, a person is the only check; under `--isolate`, `bash` calls no longer ask (ISO-03) | A sandbox with undo exists (version 2 plans) and evals show the model's own judgment of risk is safe. Users already approve 93% of prompts, so the prompt is weakening as a check | Goal met another way? | `permission/services`, `prompters/terminal` |
| Container isolation (ISO) | world | Commands can't reach the rest of the machine or the network | Host execution reaches everything the user can | An OS sandbox that is as strong and needs no container runtime (version 2 plans) | Goal met another way? | `shells/container` |
| Allowlist and "always allow" (PRM-03, PRM-09) | world | Fewer prompts for commands the user trusts | Asking before each call is tiring | Asking before each call is gone | Goal met another way? | `permission`, `classifiers/shellparse` |
| Accept edits inside the project (EDT-06) | world | Fewer prompts for edits the user trusts | Asking before each edit is tiring | Asking before each call is gone | Goal met another way? | `permission` |
| Protected paths under accepted edits (D-42) | world | Edits can't plant code that tools run automatically | Allowlisted commands run project-configured programs | A sandbox, or undo once it exists (version 2, D-47), makes such writes harmless | Goal met another way? | `permission` |
| `edit` tool with a diff (EDT) | model and world | Edits are exact, and the user sees exactly what changes | Models edit more reliably with a dedicated tool, and a diff is easy to show before writing | Bash-only matches it in evals, and Zest can show changes by comparing files before and after | Eval with `edit` off, bash only | `tools/edit`, `files/osroot` |
| Tool-call and reply limits (AGT-04) | world | Cap what one run can spend | Nothing else stops a loop | The model is told its budget and stops by itself (the API's task budgets, in beta on 2026-12-09), and evals show runs end on their own | Share of runs each limit stopped | `agent/domain` |
| Spending limit per run (AGT-08) | world | Cap what one run can spend, in dollars | Step limits don't track cost | The model is told its budget and paces itself (API task budgets) | Share of runs the budget stopped | `agent/domain`, price table in `providers/anthropic` |
| Output cap, 64 KiB head and tail (SHL-05) | world | Keep the context usable and bound request size and cost | Long output fills a finite context and costs tokens | Having a cap isn't expected to expire; its size is model-tunable | Sweep the cap size in evals; share of cut output | `shells/local` |
| One tool call at a time (AGT-02) | world | Each action is approved and recorded in order | Asking before each call and the journal assume one at a time | Asking before each call is gone | Goal met another way? | `agent/services` |
| `AGENTS.md` placed in the first message (AGM) | model | The model follows the project's rules | Models don't always look for the file themselves | Evals show the model reads it unprompted when told it exists | Eval with it off | `instructions/agentsmd` |
| Session facts in the system prompt (SYS-01) | model | The model knows its environment | Cheap, and saves the model a few commands | Not worth removing for cost alone | System prompt size per eval | `agent/domain` |
| Compaction (CTX-03) | world | Long tasks don't run out of context | Context windows are finite | Tasks fit, or the model manages its own context; the trigger is model-tunable | Trigger sweep in evals; compactions per task | `providers/anthropic` |
| Shell timeout, 120 s (SHL-05) | world | A stuck command doesn't block the run | Commands hang | Not expected; the value may change | Share of timed-out commands | `shells/local` |
| Journal and *outcome unknown* recovery (SES) | world | A crash never runs an action twice | Computers crash | Actions run somewhere that rolls everything back after a crash | Goal met another way? | `session`, `journals/jsonl` |
| Process-group cleanup (SHL-04) | world | Nothing keeps running after a stop, except on the host a process that calls `setsid()` (best effort; the docs and CLI-06's first-run text say so) | Operating-system behavior | A sandbox that ends every process with it | Goal met another way? | `shells/local` |
| Key protection (KEY, SHL-03, PRV-07, PRV-08) | world | Nobody steals the API key | The key lives on the user's machine | The key never reaches the machine, for example behind a service that adds it to requests | Goal met another way? | `keys/*`, `providers/anthropic` |
| Output sanitizing (SHL-06) | world | Output can't take over the terminal or hide text | Terminals obey escape sequences | Not expected | Confirm the goal still holds; no eval | `sanitizers/ansi` |
| Strict tool-input decoding (BSH-01, BSH-02) | world | The approved action is the action that runs | JSON decoders disagree on duplicate and case-variant keys | Not expected | Confirm the goal still holds; no eval | `tools/*` |
| Faithful provider data (PRV-05) | world | The API accepts the conversation | The API's prefix check on replayed thinking | The API drops the check | Each API version change | `providers/anthropic` |
| Retries (PRV-06) and stall timeout (PRV-11) | world | Short API failures don't end a run, and a silent stream doesn't hang it | Networks and servers fail | Not expected | Confirm the goal still holds; no eval | `providers/anthropic` |
| No controlling terminal for commands (SHL-04) | world | Commands can't write to or read from the user's terminal | Terminals obey escape sequences and give keystrokes to whoever reads them | Not expected | Confirm the goal still holds; no eval | `shells/local` |
| Fresh shell per call, stdin `/dev/null` (BSH-03, SHL-03) | world | Each call stands alone, so approval, the journal and recovery see one complete action | A persistent shell carries hidden state between approvals | A sandbox or snapshot makes hidden state harmless, or the trained tools win the A/B (OD-05) | Goal met another way? | `shells/local` |
| Output-token ceiling per reply (D-24) | world | Cap the cost of one reply | Thinking and output share `max_tokens` | The model paces its own output | Share of `max_tokens` stops per eval | `providers/anthropic` config |
| Size caps: `AGENTS.md` 32 KiB, edits and tool input 1 MiB (AGM-01, EDT-02, BSH-01) | world | Bound memory, context and request size | Inputs can be huge or hostile | Not expected; sizes may change | Confirm the goal still holds; no eval | `instructions/agentsmd`, `tools/*` |
| Tool descriptions and result texts, *outcome unknown* and *not run* included (SYS-01, AGT-07, SES-05) | model | The model uses the tools correctly and acts sensibly after recovery | Wording steers today's models | A shorter wording does as well in evals | Smoke tier on every change; eval with shorter wording | `tools/*`, `agent/domain` |

## Rules

- A pull request that adds a mechanism adds its row. One that removes a mechanism removes its row and says why in the release notes.
- Each *model* mechanism can be switched off for evals by a hidden command-line flag that is never read from config or the environment, is recorded in the session journal, and isn't part of the public contract. It can switch off only a *model* mechanism, or the model half of a mixed one (for `edit`, a bash-only run).
- When the default model changes, every row is re-checked as its Re-check column says, and the result goes into the eval report.
  - A *model* mechanism is removed in the next minor release when the paired interval for (off − on) lies above −3 points, unless the maintainer records a reason to keep it.
  - When the result is inconclusive, the mechanism stays and more trials run until the interval settles it. A cost saving alone never removes it.
  - An eval that runs with `--yes` says nothing about the value of asking the user, so it never removes a *world* mechanism such as approval; that needs its goal met another way.
  - A mechanism of both kinds stays while its *world* goal has no other way to be met.
- Removing a mechanism deletes its adapter or file and its wiring line in `cmd/`. If removal needs edits spread across the core, the port is wrong and is fixed first.
- The register is also reviewed before each release, not only when the default model changes, because an API version, an OS release or a container runtime can change a *world* row too. A row of both kinds lists its model part and its world part separately.
