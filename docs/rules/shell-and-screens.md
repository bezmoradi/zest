# Shell commands and screens

A user can do the same thing from the shell (`zest config set`) and inside Zest (`/settings`). Both must act alike.

- **One function does the work, and both sides call it.** Checking a value, writing a file and deciding what else has to change belong to that function. Each side only asks the user and shows the result. Never write the logic a second time for the other side.
- **Everything a screen saves can be done from the shell too**, with a command, or by editing a plain file where the docs say how. Choices that end with the session need no command.
- **Both sides show every warning and every refusal** the shared function returns. Neither drops one.
- **A difference is a decision.** `zest config set` writes only the key it names, so where a screen also changes another key, the shell warns and names the command that does it. A screen may also apply the change to the open session. Document any other difference in `docs/reference/commands.md`.
- **What a screen saves to `config.toml` is written with the session's own sources**, `ownConfig.sources()` (`cmd/zest/own-config.go`), whose `Writing` hook takes over what the write changed and nothing else. A save past it doesn't apply by itself, and the next run names the user's own choice as something new that waits for `/reload`.
- **Change both sides in one commit**, with a Proctor scenario for each.
- **A screen draws text that holds a command through the theme's `prose`**, which turns its backticks into the color of code; the shell, an editor and the journal show them ([gates](gates.md) has the rule on backticks). Text the user approves, and other people's commands, prompts, paths and descriptions in a list, never go through `prose`: `exactLines`, `exactly` in a record or a cell marked `exact` in a message shows them as they are. Text from outside keeps its backticks there by itself ([trust](trust.md)).
