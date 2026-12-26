package main

import (
	"fmt"
	"runtime/debug"

	"github.com/spf13/cobra"
)

const VERSION = "v0.6.0"

var stamp string

var zestVersion = buildVersion()

func buildVersion() string {
	if stamp != "" {
		return stamp
	}
	text := VERSION + "+unstamped"
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return text
	}
	var revision string
	var modified bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if len(revision) >= shortRevision {
		text += ".g" + revision[:shortRevision]
	}
	if modified {
		text += ".dirty"
	}
	return text
}

const shortRevision = 7

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print Zest's version",
		Args:  exactArgs(0, "zest version takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "zest %s\n", zestVersion)
			return err
		},
	}
}
