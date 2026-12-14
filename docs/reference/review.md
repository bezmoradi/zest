# `/review`

`/review` reviews everything on your branch that main doesn't have, with several reviewers at once, then merges their findings, has each serious one checked, and shows one numbered report. Zest never fixes anything by itself: ask for the fixes you want by number, such as "fix 1 and 3". It works in the terminal UI and over [ACP](acp.md), not under `--print`.

`/review <focus>` adds where the reviewers should start, such as `/review the new retry loop in stream.go`. Each reviewer starts there, then covers the rest of the change; the focus doesn't limit what is reviewed, and the report repeats it and says so. Control characters are removed, and it can be at most 10,000 characters. The merge and the adjudicators don't get it.

## What it reviews

- **The change:** the commits since the branch split off main, the uncommitted edits, and new files not yet added to git (ignored files are left out). Outside a git repository it refuses: `/review needs a git repository, and this folder isn't in one`. With nothing to review it refuses too, and says so.
- **Main** is the local copy, never fetched: `origin/HEAD`, then `origin/main`, then `origin/master`; without `origin`, the remote the branch tracks or the only remote, tried the same way; without any remote, the local branch `main`, then `master`. When none is found it refuses and names what it tried and the fix, such as `git remote set-head origin --auto`. The report always names the base and, for a remote, how long ago it was fetched, such as `Main is origin/main at 3f2a9c1, as fetched 2d 3h ago (Zest doesn't fetch; run git fetch for a newer one).`, or that the time is unknown.
- **A repository with no commits**, or a branch that shares no commit with main, is reviewed file by file as new, and the report's first line says so.
- **The diff** goes to each reviewer inline up to 256 KiB. A larger one is saved in the session's folder of [saved full outputs](read.md#saved-full-output), which the reviewers read without asking, and the brief names it with the list of changed files.
- **Left out of the diff and named:** files whose names look secret, such as `.env`, and Zest's own config and state files. A reviewer that reads one asks first, as any read does.
- **Git is run safely:** with `--no-textconv` and `--no-ext-diff`, and with fsmonitor and hooks off. When the repository's own config sets a filter, which git would run on the change's files, `/review` refuses and names the key and its program. The one exception is Git LFS's filter exactly as `git lfs install` writes it (`git-lfs clean -- %f`, `git-lfs smudge -- %f` or `git-lfs filter-process`, with or without `--skip`); anything added to it, such as `; another-command`, is refused, since git runs the value through a shell: `.git/config`, a file it includes with `include.path`, and `.git/config.worktree` all count, while filters in your global and system config don't. A symlink in the change is reviewed as its target path, and `/review` never reads through it.
- Reviewers read the live files, not a snapshot. When HEAD or a changed file moves during the review, the report names what changed.

## Who reviews

Every reviewer Zest carries, picked by the change, all at once, with no cap:

- **Always:** `adversarial` and `security`.
- **For any code:** `slop`, `architecture` and `design-pattern`.
- **By what the change holds**, its paths or its diff: `go`, `python`, `typescript`, `react`, `ui`, `css`, `web-components`, `database`, `docker`, `kubernetes`, `terraform` and `opentelemetry`.

The report lists each reviewer it skipped with the reason, such as `- python (no Python code in the change)`. The prompts are copies of knackpack's reviewers, kept in sync by hand, with their model lines dropped and the part about tools rewritten for Zest; the code-health reviewer isn't carried, since it reviews a whole code base, not a change.

Each reviewer runs in a fresh conversation of its own, like the [explore helper](explore.md), with the session's model and provider. Its first message holds the change, the base, the focus if you gave one, and every prompt you typed in this session, oldest first, before `/compact` and a resume too (not before `/new`): skill commands as you typed them, pastes in full, images as a note, and without the `AGENTS.md` block or an attached review report. Claude's replies are left out.

- **Tools:** `read` and `search` under the session's usual rules, and `bash`, which asks first under the session's usual approval rules, autopilot and the allowlist included. Autopilot is read when each command is about to run, so turning it on or off during a review applies to the reviewers' next commands. No edits, background shells, explore, skills or MCP tools.
- **Hooks:** your `before_tool` hooks run before each of its calls; `turn_end` hooks don't run for it.
- **Limits:** none of its own. Each reviewer and adjudicator follows `agent.max_turns` and `agent.max_tool_calls` ([Configuration](config.md)), counting its own replies and tool calls; at one it writes a short summary, which becomes its report, and its row says so. `agent.max_run_cost_usd` counts the whole review: at it, every reviewer stops, and the finished reports are saved as when you stop it.

## Then

1. **Merge.** When any reviewer reported a finding, one more request gets every report and only one tool, `merged_findings`, to send the merged list: duplicates become one finding naming every reviewer that found it, and open risks are listed apart. A reviewer whose findings table can't be read counts as `findings not counted`; its report still goes to the merge. When the merge fails, such as when the model doesn't call the tool, the report says why and lists each reviewer's findings as it reported them, not adjudicated.
2. **Adjudicators.** Each Critical or High merged finding goes to a fresh adjudicator of its own, however many reviewers reported it; they run at once. An adjudicator sees only the finding's claim, its location, the proposed correction and where the change is, and reads the files itself, and answers with a verdict on its first line (`HOLDS`, `HOLDS ONLY IF`, `REFUTED` or `UNRESOLVED`) and whether the fix works (`Fix: works`, `doesn't work` or `untested`). A reply whose first line isn't exactly one verdict leaves the finding where the merge put it, marked `not checked`.
3. **The report.** One report, numbered across three groups so that you can name findings by number:
   - **Fix now**, **Your decision** and **Won't fix**, as the merge sorted them, with Zest's fixed rules on top: `HOLDS` keeps a finding's group, `HOLDS ONLY IF` and `UNRESOLVED` move it to your decision, `REFUTED` moves it to won't fix, and a finding not checked stays. Open risks go under your decision.
   - Each finding shows its severity, title, location and the reviewers that found it, then the adjudicator's verdict for a serious one, its evidence and its fix.

## While it runs

In the terminal UI a panel directly above the input box takes the place of the working line. Its header names what is reviewed and the base, the time so far and the keys, such as `/review of the change against main (base main at 3f2a9c1) 42s · Tab to stop one · Ctrl+C to stop all`. Below it is one row per reviewer, then one for the merge and one per adjudicator, each with what it is doing now (`thinking`, `reading stream.go`, `running go test ./...`, `writing`), its cost and its time, then, once it ends, `✓` with its finding count, `stopped by you`, or failed with why. The input box and the status line stay where they are; you can type a prompt to queue it.

- **A short window:** the panel takes at most half the window. Finished rows fold first into one line, such as `✓ 3 done`, then running rows past the room left into `… and 2 more running`.
- **A narrow window:** each row drops what it is doing first, then its cost, and always keeps its mark, its name and its time. A resize redraws it.
- **Approvals:** a reviewer's command asks with the usual approval screen, which replaces the panel and names the reviewer, such as `The security reviewer asks: Run this command?`. When several reviewers ask at once, their prompts come one at a time in the order they asked, with a line such as `2 more approvals waiting`, while the other reviewers keep working. `n` or Esc denies only the shown call; `a` adds the allowlist entry, and a queued call it covers then runs without its own prompt.
- **Stopping one:** Tab moves from the input into the panel, Up and Down pick a row (marked `›`), `s` stops it, and Tab or Esc goes back to the input; the status line shows these keys while the panel has focus. A stopped reviewer's findings so far are lost, and the report says it was stopped; a stopped adjudicator leaves its finding marked `not checked (stopped by you)`; the rest carry on. When every reviewer ends without finishing, at least one of them stopped this way, the review ends as Ctrl+C ends it: `review stopped by you; no reviewer had finished, so nothing was saved`. `s` on a finished row does nothing, and on the merge row it says only Ctrl+C stops it.
- **Stopping all:** Ctrl+C, or Esc in the input, stops every reviewer and makes no new request. The reports of the reviewers and adjudicators that had finished are saved to a file, after a list of where each one was when it stopped, and the line names the file; with none finished, the line says nothing was saved. The spending limit stops a review the same way. Nothing goes to the model.

When it ends, the panel becomes one line in the conversation, such as `✓ review finished: 7 reviewers, 4 findings (1 fix now, 2 your decision, 1 won't fix) in 3m 12s, $1.84`, followed by the report. A [desktop notification](config.md#desktop-notifications) is sent when a review finishes, fails or stops at the spending limit, as for a run, not when you stop it.

## The saved file and the next prompt

- **The file:** each report is also saved, with an appendix holding every reviewer's, the merge's and each adjudicator's full text, to `reviews/<session-id>/<UTC time>.md` in Zest's [state folder](files.md) (folders mode 0700, the file 0600). The report names it. It is deleted with its session, by `zest sessions rm` and by `sessions.retention_days`.
- **The next prompt:** a finished review's report goes to Claude in front of the next prompt you send, inside a `<review-report>` block, as the `AGENTS.md` block does. The screen shows only what you typed. A newer finished review's report replaces one that wasn't sent yet, while a review that is stopped, fails or reaches the spending limit leaves it in place; a resumed session still sends the one it hadn't sent.
- **The journal:** each reply's usage as a `usage` record, then one `review` record with the report, how it ended and the file ([The journal](journal.md)). The reviewers' own conversations aren't recorded.

## Over ACP

`/review` is one of the commands Zest advertises. Each reviewer, the merge and each adjudicator shows as a tool call that goes from `in_progress` to `completed`, `failed` or `cancelled`, with its doing-now text or its result as content. A reviewer's command asks with `session/request_permission`, its title naming the reviewer. The summary arrives as a notice and the report as an agent message. `session/cancel` stops the whole review; stopping one reviewer from the editor isn't offered.
