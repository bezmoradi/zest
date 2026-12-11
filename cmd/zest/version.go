package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

const VERSION = "v0.1.0"

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print Zest's version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "zest %s\n", VERSION)
			return err
		},
	}
}
