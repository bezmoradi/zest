package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	mcpList       = "mcp"
	extensionList = "extension"

	descriptionIndent = "  "
	kindColumn        = len("protected-files")
)

var (
	ruleLists  = []string{"allow", "deny", "ask"}
	namedLists = map[string]string{mcpList: permission.MCPAllowKey, extensionList: permission.ExtensionAllowKey}
)

func newPermissionsCommand(stdout, stderr io.Writer, exitCode *int, kills *killSwitch, load configLoader, sources func() configs.Sources) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "permissions",
		Short: "Show or change permission rules and what autopilot asks about",
		Long: "`zest permissions add` and `zest permissions remove` change permissions.allow,\n" +
			"permissions.deny or permissions.ask in the config file, as `zest config add` and\n" +
			"`zest config remove` do. A rule is a command, such as 'npm test', or 'npm *' for\n" +
			"every npm command.\n" +
			"\n" +
			"`zest permissions add mcp <server>__<tool>` starts that MCP server, reads the\n" +
			"tool's fingerprint from it, shows the tool and allows it as it is now, so its\n" +
			"calls run without asking until the server changes it.\n" +
			"\n" +
			"`zest permissions on <kind>` and `zest permissions off <kind>` choose what\n" +
			"autopilot asks about, in permissions.autopilot_asks. `all` stands for every\n" +
			"kind.\n" +
			"\n" +
			"The kinds:\n" + kindsHelp(),
		Args: subcommandArgs("`zest permissions` takes list, add, remove, on or off"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List autopilot's kinds, the rules and the allowed tools",
		Args:  exactArgs(0, "`zest permissions list` takes no arguments"),
		RunE: func(*cobra.Command, []string) error {
			return listPermissions(stdout, exitCode, load, sources())
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "add <allow|deny|ask|mcp> <rule|tool>",
		Short: "Add a rule, or allow an MCP tool by its name",
		Example: "  zest permissions add allow 'npm test'\n" +
			"  zest permissions add deny 'git push *'",
		Args: permissionArgs(append([]string{mcpList}, ruleLists...), "`zest permissions add` takes allow, deny or ask and a rule, such as `zest permissions add allow 'npm *'`, or mcp and a tool, such as `zest permissions add mcp github__search_issues`"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if args[0] == mcpList {
				return allowMCPTool(cmd.Context(), stdout, stderr, exitCode, kills, load, sources(), args[1])
			}
			return addConfig(cmd.Context(), stdout, stderr, exitCode, sources(), "permissions."+args[0], args[1])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "remove <allow|deny|ask|mcp|extension> <rule|tool|number>",
		Short: "Remove a rule or an allowed tool, by its text or its number",
		Example: "  zest permissions remove allow 'npm test'\n" +
			"  zest permissions remove deny 1",
		Args: permissionArgs(append([]string{mcpList, extensionList}, ruleLists...), "`zest permissions remove` takes allow, deny or ask and a rule, or mcp or extension and a tool, or the number of one, such as `zest permissions remove allow 'npm *'`"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return removeConfig(cmd.Context(), stdout, stderr, exitCode, sources(), permissionKey(args[0]), args[1])
		},
	})
	cmd.AddCommand(newAskKindCommand(stdout, stderr, exitCode, sources, "on", "Let autopilot ask about a kind of action", true))
	cmd.AddCommand(newAskKindCommand(stdout, stderr, exitCode, sources, "off", "Stop autopilot from asking about a kind of action", false))
	return cmd
}

func newAskKindCommand(stdout, stderr io.Writer, exitCode *int, sources func() configs.Sources, verb, short string, on bool) *cobra.Command {
	return &cobra.Command{
		Use:     verb + " <kind|all>",
		Short:   short,
		Long:    short + ",\nor about every kind with `all`.\n\nThe kinds:\n" + kindsHelp(),
		Example: fmt.Sprintf("  zest permissions %[1]s publish\n  zest permissions %[1]s all", verb),
		Args:    askKindArgs(verb),
		RunE: func(cmd *cobra.Command, args []string) error {
			turned, err := askSwitchOf(args[0], on)
			if err != nil {
				*exitCode = configWriteExit(err)
				return err
			}
			return switchAsks(cmd.Context(), stdout, stderr, exitCode, sources(), turned)
		},
	}
}

func askKindArgs(verb string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) != 1 {
			return usageError{fmt.Sprintf("`zest permissions %s` takes one kind, such as `zest permissions %s publish`, or `all`", verb, verb)}
		}
		if _, named := asks.Named(args[0]); !named && args[0] != asks.Every {
			return usageError{asks.Unknown(args[0]) + ", or all; " + nothingWritten}
		}
		return nil
	}
}

func kindsHelp() string {
	var b strings.Builder
	for _, kind := range asks.All() {
		fmt.Fprintf(&b, "  %-*s  %s\n", kindColumn, kind.Name(), kind.Label())
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func kindStates(inForce asks.Set) string {
	var b strings.Builder
	for _, kind := range asks.All() {
		state := "off"
		if inForce.Has(kind) {
			state = "on"
		}
		fmt.Fprintf(&b, "  %-*s  %-3s  %s\n", kindColumn, kind.Name(), state, kind.Label())
	}
	return b.String()
}

func listPermissions(stdout io.Writer, exitCode *int, load configLoader, src configs.Sources) error {
	cfg, err := loaded(exitCode, load)
	if err != nil {
		return err
	}
	sanitizer := newSanitizer()
	var b, rows strings.Builder
	fmt.Fprintf(&b, "config file: %s\n\nautopilot asks about\n%s\n", sanitizer.Reveal(cfg.Paths.UserConfig()), kindStates(cfg.User.AskKinds()))
	for _, list := range slices.Concat(ruleLists, []string{mcpList, extensionList}) {
		entries, err := configs.ListEntries(src, permissionKey(list))
		if err != nil {
			*exitCode = configWriteExit(err)
			return errors.New(sanitizer.Reveal(err.Error()))
		}
		if len(entries) == 0 {
			fmt.Fprintf(&rows, "%s\tnone\n", list)
		}
		for i, entry := range entries {
			fmt.Fprintf(&rows, "%s\t%d\t%s\n", list, i+1, sanitizer.Reveal(entry))
		}
	}
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	_, err = io.WriteString(w, rows.String())
	if err = errors.Join(err, w.Flush()); err != nil {
		*exitCode = agentdomain.ExitError
		return fmt.Errorf("laying out the permission rules: %w", err)
	}
	b.WriteString("\nWith autopilot off, Zest asks before every command your allow list doesn't cover.\n")
	_, err = io.WriteString(stdout, b.String())
	return err
}

func permissionKey(list string) string {
	if key, ok := namedLists[list]; ok {
		return key
	}
	return "permissions." + list
}

func permissionArgs(lists []string, msg string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) != 2 || !slices.Contains(lists, args[0]) {
			return usageError{msg}
		}
		return nil
	}
}

func allowMCPTool(ctx context.Context, stdout, stderr io.Writer, exitCode *int, kills *killSwitch, load configLoader, src configs.Sources, name string) error {
	if err := configs.CheckProxy(os.Getenv); err != nil {
		*exitCode = agentdomain.ExitUsage
		return err
	}
	cfg, err := loaded(exitCode, load)
	if err != nil {
		return err
	}
	sanitizer := newSanitizer()
	server, err := serverOfTool(cfg, name, sanitizer)
	if err != nil {
		return err
	}
	defer context.AfterFunc(ctx, func() { kills.leave(stderr) })()
	client := mcp.Connect(ctx, mcpConfig(ctx, cfg, []mcp.Server{mcpServer(server)}, sanitizer, nil, kills))
	state := client.States()[0]
	kills.leave(stderr)
	closeErr := stopListed(ctx, client)
	if ctx.Err() != nil {
		*exitCode = agentdomain.ExitInterrupted
		return errors.Join(errors.New("allowing the MCP tool was stopped; "+nothingWritten), closeErr)
	}
	if state.Err != nil {
		*exitCode = agentdomain.ExitError
		return errors.Join(fmt.Errorf("the MCP server %s is off: %s; %s", server.Name, sanitizer.Sanitize(state.Err.Error()), nothingWritten), closeErr)
	}
	at := slices.IndexFunc(state.Tools, func(t *mcp.Tool) bool { return t.Name() == name })
	if at < 0 {
		*exitCode = agentdomain.ExitUsage
		return errors.Join(usageError{fmt.Sprintf("the MCP server %s offers no tool %s; `zest mcp list` shows its tools; %s", server.Name, sanitizer.RevealLine(strings.TrimPrefix(name, server.Name+mcp.Separator)), nothingWritten)}, closeErr)
	}
	return errors.Join(saveMCPTool(stdout, stderr, exitCode, cfg, src, state.Tools[at], sanitizer), failedStop(exitCode, closeErr))
}

func failedStop(exitCode *int, err error) error {
	if err != nil && *exitCode == agentdomain.ExitSuccess {
		*exitCode = agentdomain.ExitError
	}
	return err
}

func saveMCPTool(stdout, stderr io.Writer, exitCode *int, cfg configs.Config, src configs.Sources, tool *mcp.Tool, sanitizer contracts.Sanitizer) error {
	description := strings.ReplaceAll(sanitizer.Reveal(tool.Description()), "\n", "\n"+descriptionIndent)
	if _, err := fmt.Fprintf(stdout, "%s: %s\nfingerprint: %s\n", tool.Name(), description, tool.Fingerprint()); err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	path := cfg.Paths.UserConfig()
	kind, err := configs.AddMCPTool(src, permission.MCPAllowEntry{Tool: tool.Name(), Fingerprint: tool.Fingerprint()})
	if err != nil {
		*exitCode = configWriteExit(err)
		return errors.New(sanitizer.Reveal(err.Error()))
	}
	entry, shownPath := configs.Quote(tool.Name()), sanitizer.Reveal(path)
	saved := fmt.Sprintf("Added %s to %s in %s.", entry, permission.MCPAllowKey, shownPath)
	switch kind {
	case permission.EffectAllowlistUpdated:
		saved = fmt.Sprintf("The tool changed since you allowed it: saved its new fingerprint in %s in %s.", permission.MCPAllowKey, shownPath)
	case permission.EffectAllowlistHad:
		saved = fmt.Sprintf("%s is already in %s with this fingerprint; nothing was written.", entry, permission.MCPAllowKey)
	}
	if _, err := fmt.Fprintln(stdout, saved); err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	return printSavedWarnings(stderr, sanitizer, src, permission.MCPAllowKey)
}

func serverOfTool(cfg configs.Config, name string, sanitizer contracts.Sanitizer) (configs.MCPServer, error) {
	named, _, ok := strings.Cut(name, mcp.Separator)
	if !ok || !configs.ValidMCPToolName(name) {
		return configs.MCPServer{}, usageError{fmt.Sprintf("%s isn't an MCP tool's name: write <server>%s<tool>, as `zest mcp list` shows it; %s", quoted(sanitizer, name), mcp.Separator, nothingWritten)}
	}
	for _, s := range cfg.MCPServers {
		if s.Name == named && !s.Enabled {
			return configs.MCPServer{}, usageError{fmt.Sprintf("the MCP server %s is off in %s, so Zest doesn't start it to read its tool; `zest mcp on %s` turns it on; %s", named, sanitizer.Reveal(cfg.Paths.UserConfig()), named, nothingWritten)}
		}
		if s.Name == named {
			return s, nil
		}
	}
	return configs.MCPServer{}, usageError{fmt.Sprintf("no MCP server named %s in %s; %s", named, sanitizer.Reveal(cfg.Paths.UserConfig()), nothingWritten)}
}
