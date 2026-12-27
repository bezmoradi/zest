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
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

const (
	guideName        = "zest"
	guideDescription = "A guide to Zest, the coding agent you run in: its commands, settings and keys. Load it when the user asks what Zest can do, or how to use it, set it up or fix it."
	sourceAddress    = "https://github.com/bezmoradi/zest/blob/" + VERSION + "/"
	docsAddress      = sourceAddress + "docs/"
	guideIntro       = "You run inside Zest %s, a minimalist coding agent for the terminal. This guide is made from Zest's own help, so it fits this version. " +
		"Answer the user's question from it in a few words, with the exact command, key or setting. The user types the commands of the session and presses the keys; you can't. " +
		"For how something works, or an example, open the document that covers it: call the skill tool with the name `" + guideName + "` and, as `file`, a path from the list of documents. They are part of this version and need no network. " +
		"When they don't answer the question either, say so and name the documentation, %s: don't guess.\n"
	guideDocumentsNote = "Each line is a path and what the document answers. Add a section's heading in lowercase with hyphens, as in `reference/commands.md#undo`, to open only that section; a link in a document names one the same way, and a link with a web address leads to a page that isn't part of this guide. A long document gives its sections instead of its whole text.\n\n"
	guideSettings      = "Each line is a key with its default, and the values it takes when there are only a few. The user's own values can differ: `zest config show` prints them with the config file's path. " +
		"`zest config set <key> <value>` changes one, `zest config unset <key>` takes it back to the default, and `zest config add <key> <entry>` and `zest config remove <key> <entry>` change a list, except `extensions`, which the `zest extension` commands change; in the session, `/settings` changes any setting that has a name here, those of a provider only while it is the one in use, and so does its name in lowercase with hyphens, as in `/command-timeout 300`. The telemetry headers are secret, so they change only in the config file, by hand.\n\n"
)

func builtInGuide() instructions.BuiltIn {
	return instructions.BuiltIn{Name: guideName, Description: guideDescription, Text: guideText, Documents: guideDocuments}
}

func guideText() (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, guideIntro, zestVersion, docsAddress+"README.md")
	b.WriteString("\n## Documents\n\n" + guideDocumentsNote)
	if err := writeGuideDocuments(&b); err != nil {
		return "", err
	}
	b.WriteString("\n## Commands in the session\n\n")
	for _, row := range tui.CommandHelp() {
		fmt.Fprintf(&b, "- `%s`: %s\n", row[0], row[1])
	}
	b.WriteString("\n## Keys in the session\n\n")
	for _, row := range tui.KeyHelp() {
		fmt.Fprintf(&b, "- %s: %s\n", row[0], row[1])
	}
	b.WriteString("\n## Settings\n\n" + guideSettings)
	if err := writeGuideSettings(&b); err != nil {
		return "", err
	}
	b.WriteString("\n## The `zest` command\n")
	var exitCode int
	writeGuideCommand(&b, newRootCommand(strings.NewReader(""), io.Discard, io.Discard, &exitCode, nil))
	return b.String(), nil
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
		b.WriteString(". " + row.About + ".")
	}
	b.WriteString("\n")
}

func writeGuideCommand(b *strings.Builder, cmd *cobra.Command) {
	about := cmd.Long
	if about == "" {
		about = cmd.Short
	}
	fmt.Fprintf(b, "\n### `%s`\n\n%s\n", cmd.UseLine(), strings.TrimSpace(about))
	nameSwitchesAlone(cmd.Flags())
	if flags := strings.TrimRight(cmd.NonInheritedFlags().FlagUsages(), "\n"); flags != "" {
		b.WriteString("\n" + flags + "\n")
	}
	for _, sub := range cmd.Commands() {
		if sub.IsAvailableCommand() {
			writeGuideCommand(b, sub)
		}
	}
}
