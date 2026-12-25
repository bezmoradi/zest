package main

import (
	"io"
	"slices"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
)

var permissionLists = []string{"allow", "deny", "ask"}

func newPermissionsCommand(stdout, stderr io.Writer, exitCode *int, sources func() configs.Sources) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "permissions",
		Short: "Add or remove an allow, deny or ask rule in the config file",
		Long:  "zest permissions add and remove change permissions.allow, permissions.deny or\npermissions.ask in the config file, as zest config add and remove do. A rule is\na command, such as 'npm test', or 'npm *' for every npm command.",
		Args:  subcommandArgs("zest permissions takes add or remove"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "add <allow|deny|ask> <rule>",
		Short: "Add a rule, such as zest permissions add allow 'npm *'",
		Args:  permissionArgs("zest permissions add takes allow, deny or ask and a rule, such as zest permissions add allow 'npm *'"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return addConfig(cmd.Context(), stdout, stderr, exitCode, sources(), "permissions."+args[0], args[1])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "remove <allow|deny|ask> <rule|number>",
		Short: "Remove a rule, by the rule or its number in zest config show",
		Args:  permissionArgs("zest permissions remove takes allow, deny or ask and a rule or its number, such as zest permissions remove allow 'npm *'"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return removeConfig(cmd.Context(), stdout, stderr, exitCode, sources(), "permissions."+args[0], args[1])
		},
	})
	return cmd
}

func permissionArgs(msg string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) != 2 || !slices.Contains(permissionLists, args[0]) {
			return usageError{msg}
		}
		return nil
	}
}
