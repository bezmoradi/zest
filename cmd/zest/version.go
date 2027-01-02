package main

import (
	"fmt"
	"regexp"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
)

const withoutRecord = "(devel)"

var (
	stamp          string
	zestVersion    = buildVersion()
	commitInRecord = regexp.MustCompile(`-g?([0-9a-f]{7,40})(?:[-+]dirty)?$`)
)

func buildVersion() string {
	if stamp != "" {
		return stamp
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return withoutRecord
}

func sourceRevision() string {
	if commit := commitInRecord.FindStringSubmatch(zestVersion); commit != nil {
		return commit[1]
	}
	if zestVersion == withoutRecord {
		return "main"
	}
	return strings.TrimSuffix(strings.TrimSuffix(zestVersion, "-dirty"), "+dirty")
}

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print Zest's version",
		Args:  exactArgs(0, "`zest version` takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "zest %s\n", zestVersion)
			return err
		},
	}
}
