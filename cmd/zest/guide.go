package main

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	guideName        = tui.GuideName
	guideDescription = "A guide to Zest, the coding agent you run in: its commands, settings, keys and costs. Load it to start, use, set up or fix Zest, to add a command, tool, check or theme to it, when the user gives a rule that must last, such as \"from now on, always ask me before you …\", or for why it asked or refused. Load it also when the user asks what \"you\" can do or how to make the best use of \"you\": Zest is meant too."
	guideIntro       = "You run inside Zest %s, a minimalist coding agent for the terminal. This guide is made from Zest's own help, so it fits this version. " +
		"It is about the Zest program, never about the project that is open: in the user's question, \"you\" and \"what can you do\" mean Zest. For a question about what Zest can do, name six to eight features of Zest itself from the lists of commands, keys and settings below, such as autopilot, builder mode, `/review`, `/undo`, `/fork`, `/sessions`, background shells and MCP servers: one line each, first what the user wants, in their words, then the command, key or setting for it, as in \"Take back what the last task changed in your files: `/undo`\". Leave out what any coding agent does, such as explaining a project or changing code. For a question about how to make the best use of Zest or of \"you\", first say in two or three lines how to ask: the result you want, how to tell that it is done, and what must stay as it is. Then name those features. " +
		"Answer the user's question from it in a few words, with the exact command, key or setting. The user types the commands of the session and presses the keys; you can't. A skill starts with `/` and its name, as `/<name>`. " +
		"For how something works, or an example, open the document that covers it: call the skill tool with the name `" + guideName + "` and, as `file`, a path from the list of documents. They are part of this version and need no network. " +
		"When they don't answer the question either, say so and name the documentation, %s: don't guess. " +
		"When the user asks nothing, or how to start, open `guides/getting-started.md#your-first-task` and lead them through it one step at a time: give one step, and wait until they say how it went. " +
		"When the user wants a command, a tool, a check before something runs, a rule that must hold from now on, colors, another place for something around the input or anything else added to Zest, to \"you\" or to \"yourself\", build it instead of explaining it: open `guides/what-to-use.md#add-something-to-zest` first, and follow it and the page it names. " +
		"For a goal, open `guides/what-to-use.md`; for a problem, `guides/troubleshooting.md`. For what the model sees, and why it knows or forgets something, open `reference/context.md`. " +
		"Before you run `zest extension add` or `zest extension pin` yourself, open `reference/extensions.md#when-the-model-installs-one`: the command can't ask the user from there, so you name the doors to them first. " +
		"When your answer has Zest ask less, runs code the user may not trust or relies on `/undo`, name the main risk in one sentence. " +
		"Never ask the user for an API key or another secret: `zest key set`, typed in the shell, and K in the list of `/provider` take a key without showing it to you.\n"
	guideDocumentsNote = "Each line is a path and what the document answers. Add a section's heading in lowercase with hyphens, as in `reference/commands.md#undo`, to open only that section; a link in a document names one the same way, and a link with a web address leads to a page that isn't part of this guide. A long document gives its sections instead of its whole text.\n\n"
	shellHelpPath      = "reference/zest-command.md"
	guideShellNote     = "Each line is a command typed in the shell. For its options, values and an example, open `" + shellHelpPath + "`, or only its section.\n\n"
	guideOwnKeys       = "The user has chosen some of these keys in `[ui.keys]`. The documents name Zest's own keys, so name the user's key instead: "
	guideSettings      = "Each line is a key with its default, and the values it takes when there are only a few. The user's own values can differ: `zest config show` prints them with the config file's path. " +
		"`zest config set <key> <value>` changes one, `zest config unset <key>` takes it back to the default, and `zest config add <key> <entry>` and `zest config remove <key> <entry>` change a list, except `extensions`, which the `zest extension` commands change; in the session, `/settings` changes any setting that has a name here, those of a provider only while it is the one in use, and so does the command at the end of its line, as in `/command-timeout 300`. Name that command first: it is the shortest way, and it always means the provider in use. A key with a provider's name in it counts for that provider only, and this guide doesn't know which one the user has, so say that the name in the key has to be theirs. The telemetry headers are secret, so they change only in the config file, by hand.\n\n"
)

func sourceAddress() string {
	return "https://github.com/bezmoradi/zest/blob/" + sourceRevision() + "/"
}

func builtInGuide(paths configs.Paths, keys screen.Shortcuts, isolated bool) instructions.BuiltIn {
	return instructions.BuiltIn{Name: guideName, Description: guideDescription, Text: func() (string, error) { return guideText(paths, keys, isolated) }, Documents: guideDocuments}
}

func guideFolder(paths configs.Paths, isolated bool) string {
	about := fmt.Sprintf("Zest's config folder in this session is %s: a theme goes there, whatever folder a document names", inCode(paths.Config))
	runs := "you run"
	if isolated {
		about += ". `--isolate` is on, so a script doesn't: open `guides/what-to-use.md#with---isolate` before you add something. The user runs every `zest` command, not you"
		runs = "you give the user"
	} else {
		about += ", and a script goes in `scripts` in it"
	}
	if own := paths.UserConfig(); own != paths.CommandsConfig() {
		about += fmt.Sprintf(". The `zest` commands that show or change settings look at %s, which this session doesn't use: add %s to each one %s", inCode(paths.CommandsConfig()), inCode(execution.CommandLine([]string{"--config", own})), runs)
	}
	if paths.Home != "" && paths.Config != paths.StandardConfig {
		about += ". This session's keys, sign-ins and sessions aren't where `zest` looks for them in another shell, so for these name the command to the user, who has to set `ZEST_HOME` as for this session. The `zest` commands don't find this session's themes either, with `--config` too: once the theme's file is written, ask the user to type `/theme <name>`, which checks it and chooses it here"
	}
	return about + ".\n"
}

func inCode(text string) string {
	fence := "`"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	if len(fence) > 1 {
		return fence + " " + text + " " + fence
	}
	return fence + text + fence
}

func guideText(paths configs.Paths, keys screen.Shortcuts, isolated bool) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, guideIntro, zestVersion, sourceAddress()+"docs/README.md")
	b.WriteString(guideFolder(paths, isolated))
	b.WriteString("\n## Documents\n\n" + guideDocumentsNote)
	if err := writeGuideDocuments(&b); err != nil {
		return "", err
	}
	b.WriteString("\n## Commands in the session\n\n")
	for _, row := range tui.CommandHelp(keys) {
		fmt.Fprintf(&b, "- `%s`: %s\n", row[0], row[1])
	}
	b.WriteString("\n## Keys in the session\n\n")
	for _, row := range tui.KeyHelp(keys) {
		fmt.Fprintf(&b, "- %s: %s\n", row[0], row[1])
	}
	b.WriteString(guideChangedKeys(keys))
	b.WriteString("\n## Settings\n\n" + guideSettings)
	if err := writeGuideSettings(&b); err != nil {
		return "", err
	}
	b.WriteString("\n## The `zest` command\n\n" + guideShellNote)
	eachGuideCommand(func(cmd *cobra.Command) {
		fmt.Fprintf(&b, "- `%s`: %s\n", cmd.UseLine(), cmd.Short)
	})
	return b.String(), nil
}

func guideChangedKeys(keys screen.Shortcuts) string {
	var changed []string
	for _, own := range screen.OwnKeys() {
		if keys.Changed(own.Action) {
			changed = append(changed, screen.ShownKey(own.Key)+" is "+keys.Shown(own.Action))
		}
	}
	if len(changed) == 0 {
		return ""
	}
	return "\n" + guideOwnKeys + conversation.JoinAnd(changed) + ".\n"
}

func shellHelp() instructions.Document {
	var b strings.Builder
	b.WriteString("# The `zest` command\n")
	eachGuideCommand(func(cmd *cobra.Command) { writeGuideCommand(&b, cmd) })
	return instructions.Document{Path: shellHelpPath, About: "the full help of every `zest` command of the shell, with its options and examples.", Text: b.String()}
}

func eachGuideCommand(visit func(cmd *cobra.Command)) {
	var exitCode int
	visitWithSubcommands(newRootCommand(strings.NewReader(""), io.Discard, io.Discard, &exitCode, nil), visit)
}

func visitWithSubcommands(cmd *cobra.Command, visit func(cmd *cobra.Command)) {
	nameSwitchesAlone(cmd.Flags())
	visit(cmd)
	for _, sub := range cmd.Commands() {
		if sub.IsAvailableCommand() {
			visitWithSubcommands(sub, visit)
		}
	}
}

func writeGuideSettings(b *strings.Builder) error {
	src := configSources("")
	src.Getenv = func(string) string { return "" }
	written := map[string]bool{}
	for _, provider := range slices.Sorted(maps.Keys(src.Providers)) {
		defaults, err := configs.Config{}.WithProvider(src, provider)
		if err != nil {
			return err
		}
		for _, s := range defaults.Settings() {
			if !written[s.Key] {
				written[s.Key] = true
				writeGuideSetting(b, src, provider, s)
			}
		}
	}
	return nil
}

func writeGuideSetting(b *strings.Builder, src configs.Sources, provider string, s configs.Setting) {
	row, named := tui.SettingHelp(s.Key, provider)
	b.WriteString("- ")
	if named {
		b.WriteString(row.Name + ", ")
	}
	fmt.Fprintf(b, "`%s`", s.Key)
	if s.Value != "" {
		fmt.Fprintf(b, " = `%s`", s.Value)
	}
	if choices := configs.KeyChoices(src, s.Key); len(choices) > 0 {
		b.WriteString(" (" + strings.Join(choices, ", ") + ")")
	}
	if s.Note != "" {
		b.WriteString(": " + s.Note)
	}
	if named {
		fmt.Fprintf(b, ". %s. In the session: `%s`.", row.About, row.Command)
	}
	b.WriteString("\n")
}

func writeGuideCommand(b *strings.Builder, cmd *cobra.Command) {
	about := cmd.Long
	if about == "" {
		about = cmd.Short
	}
	fmt.Fprintf(b, "\n## `%s`\n\n%s\n", cmd.UseLine(), strings.TrimSpace(about))
	if cmd.HasExample() {
		b.WriteString("\nExample:\n\n" + cmd.Example + "\n")
	}
	if flags := strings.TrimRight(cmd.NonInheritedFlags().FlagUsages(), "\n"); flags != "" {
		b.WriteString("\n" + flags + "\n")
	}
}
