package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/browserlogin"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/ansi"
	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	secretPrompt     = "Client secret (input is hidden; press Enter if the client has none): "
	maxSecretBytes   = 4096
	descriptionWidth = 100
)

func newMCPCommand(stdin io.Reader, stdout, stderr io.Writer, exitCode *int, kills *killSwitch, load configLoader) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "List MCP servers, or sign in to a remote one",
		Long:  "MCP servers come only from [mcp.servers.<name>] tables in your config file,\nnever from the project. zest --isolate starts none of them. The model\nreaches their tools through one toolbox tool, which lists, searches, opens\nand calls them; a call asks first, as a direct call of that tool would.\n\nTo add a server, or remove one by its name:\n  zest config add mcp.servers '{name = \"files\", command = \"files-mcp\"}'\n  zest config remove mcp.servers files",
		Args:  subcommandArgs("zest mcp takes list, login <server> or logout <server>"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "Start each MCP server, and show whether it connected and its tools",
		Args:  exactArgs(0, "zest mcp list takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listMCP(cmd.Context(), stdout, stderr, exitCode, kills, load)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "login <server>",
		Short: "Sign in to a remote MCP server in your browser and save the tokens",
		Args:  exactArgs(1, "zest mcp login takes the name of one remote server"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return loginMCP(cmd.Context(), args[0], stdin, stdout, stderr, exitCode, load)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "logout <server>",
		Short: "Forget the saved sign-in of a remote MCP server",
		Args:  exactArgs(1, "zest mcp logout takes the name of one remote server"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return logoutMCP(cmd.Context(), args[0], stdout, exitCode, load)
		},
	})
	return cmd
}

func listMCP(ctx context.Context, stdout, stderr io.Writer, exitCode *int, kills *killSwitch, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	sanitizer := newSanitizer()
	if len(cfg.MCPServers) == 0 {
		_, err := fmt.Fprintf(stdout, "no MCP servers in %s; %s mcp.servers '{name = \"…\", command = \"…\"}' adds one, or with url = \"…\" a remote one\n", sanitizer.Reveal(cfg.Paths.UserConfig()), sanitizer.Reveal(configCommand(cfg, "add")))
		return err
	}
	defer context.AfterFunc(ctx, func() { kills.leave(stderr) })()
	client := mcp.Connect(ctx, mcpConfig(ctx, cfg, mcpServers(cfg), sanitizer, nil, kills))
	if ctx.Err() != nil {
		*exitCode = agentdomain.ExitInterrupted
		return errors.Join(errors.New("listing the MCP servers was stopped"), stopListed(ctx, client))
	}
	var b strings.Builder
	failed := false
	for _, state := range client.States() {
		name := state.Server.Name
		if state.Err != nil {
			failed = true
			fmt.Fprintf(&b, "%s: off: %s\n", name, sanitizer.Sanitize(state.Err.Error()))
			continue
		}
		fmt.Fprintf(&b, "%s: connected, %s\n", name, agentdomain.CountOf(len(state.Tools), "tool", "tools"))
		for _, tool := range state.Tools {
			fmt.Fprintf(&b, "  %s  %s  fingerprint %s\n", tool.Name(), firstLine(sanitizer.Sanitize(tool.Description()), descriptionWidth), tool.Fingerprint())
		}
		for _, skipped := range state.Skipped {
			fmt.Fprintf(&b, "  %s\n", sanitizer.Sanitize(skipped))
		}
	}
	_, writeErr := io.WriteString(stdout, b.String())
	kills.leave(stderr)
	closeErr := stopListed(ctx, client)
	switch {
	case ctx.Err() != nil:
		*exitCode = agentdomain.ExitInterrupted
	case failed || closeErr != nil:
		*exitCode = agentdomain.ExitError
	}
	return errors.Join(writeErr, closeErr)
}

func stopListed(ctx context.Context, client *mcp.Client) error {
	if err := errors.Join(client.NotStopped(), client.Close(context.WithoutCancel(ctx))); err != nil {
		return fmt.Errorf("stopping the MCP servers: %w", err)
	}
	return nil
}

func firstLine(text string, width int) string {
	text, _, more := strings.Cut(text, "\n")
	if more {
		text += " …"
	}
	if len([]rune(text)) <= width {
		return text
	}
	return string([]rune(text)[:width-1]) + "…"
}

func remoteServer(cfg configs.Config, name string, sanitizer contracts.Sanitizer) (configs.MCPServer, error) {
	for _, s := range cfg.MCPServers {
		if s.Name != name {
			continue
		}
		if !s.Remote() {
			return configs.MCPServer{}, usageError{fmt.Sprintf("the MCP server %s is a program Zest starts, not a remote server, so it has no sign-in", name)}
		}
		return s, nil
	}
	return configs.MCPServer{}, usageError{fmt.Sprintf("no MCP server named %s in %s", sanitizer.Sanitize(name), sanitizer.Reveal(cfg.Paths.UserConfig()))}
}

func loginMCP(ctx context.Context, name string, stdin io.Reader, stdout, stderr io.Writer, exitCode *int, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	sanitizer := newSanitizer()
	server, err := remoteServer(cfg, name, sanitizer)
	if err != nil {
		return err
	}
	if err := configs.EnsureDir(cfg.Paths.Config); err != nil {
		*exitCode = agentdomain.ExitError
		return fmt.Errorf("creating the config folder: %w", err)
	}
	tokens := mcp.NewTokenFile(cfg.Paths.Config)
	if err := tokens.Check(ctx); err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	secret := ""
	if server.ClientID != "" && server.Issuer != "" {
		if secret, err = clientSecret(ctx, stdin); err != nil {
			_, usage := errors.AsType[usageError](err)
			switch {
			case errors.Is(err, errKeyInterrupted):
				*exitCode = agentdomain.ExitInterrupted
			case !usage:
				*exitCode = agentdomain.ExitError
			}
			return err
		}
	}
	wait, cancel := context.WithTimeout(ctx, signInWait)
	defer cancel()
	command := &commandScreen{page: signInPage{service: "the MCP server " + name, stdout: stdout, stderr: stderr, sanitizer: sanitizer}}
	result, err := mcp.SignIn(wait, mcp.SignInConfig{
		Server:       mcpServer(server),
		Tokens:       tokens,
		ClientSecret: secret,
		Version:      zestVersion,
		Escapes:      ansi.NextInEscape,
		Screen:       browserlogin.Screen{Show: command.page.print, Note: command.note},
		Env:          commandEnv(cfg),
	})
	if werr := command.problem(); werr != nil {
		*exitCode = agentdomain.ExitError
		return errors.Join(err, werr)
	}
	if missing, ok := errors.AsType[*mcp.IssuerMissingError](err); ok {
		if problem := configs.MCPURLProblem(missing.Named); problem != "" {
			*exitCode = agentdomain.ExitError
			return fmt.Errorf("signing in to %s failed: the sign-in server it names %s, got %s", name, problem, configs.Quote(conversation.ShownURL(missing.Named)))
		}
		return usageError{missing.Error() + ". If you registered the app there, add this line to [" + missing.Setting() + "] in " + sanitizer.Reveal(cfg.Paths.UserConfig()) + " and run zest mcp login " + name + " again:\nissuer = " + configs.Quote(missing.Named)}
	}
	if errors.Is(err, mcp.ErrNoSignIn) {
		_, werr := fmt.Fprintf(stdout, "%s: %v\n", name, err)
		return werr
	}
	if err != nil {
		*exitCode = agentdomain.ExitError
		if ctx.Err() != nil {
			*exitCode = agentdomain.ExitInterrupted
		}
		return err
	}
	if result.PageErr != nil {
		if err := printNotice(stderr, sanitizer.Sanitize(result.PageErr.Error())); err != nil {
			*exitCode = agentdomain.ExitError
			return err
		}
	}
	_, err = fmt.Fprintf(stdout, "signed in to %s, which lists %s; the sign-in is saved in %s\n", name, agentdomain.CountOf(result.Tools, "tool", "tools"), sanitizer.Reveal(tokens.Path()))
	return err
}

func clientSecret(ctx context.Context, stdin io.Reader) (string, error) {
	if isTerminal(stdin) {
		tty, err := openTerminal("zest mcp login reads the client secret from a terminal", ", or pipe the secret to it")
		if err != nil {
			return "", err
		}
		secret, err := readHidden(ctx, tty, secretPrompt)
		if cerr := tty.Close(); cerr != nil {
			return "", errors.Join(err, fmt.Errorf("closing the terminal: %w", cerr))
		}
		return secret, err
	}
	data, err := io.ReadAll(io.LimitReader(stdin, maxSecretBytes+1))
	if err != nil {
		return "", fmt.Errorf("reading the client secret from stdin: %w", err)
	}
	if len(data) > maxSecretBytes {
		return "", fmt.Errorf("the client secret on stdin is longer than %d bytes", maxSecretBytes)
	}
	return strings.TrimSpace(string(data)), nil
}

func logoutMCP(ctx context.Context, name string, stdout io.Writer, exitCode *int, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	sanitizer := newSanitizer()
	if _, err := remoteServer(cfg, name, sanitizer); err != nil {
		return err
	}
	tokens := mcp.NewTokenFile(cfg.Paths.Config)
	removed, err := tokens.Remove(ctx, name)
	if err != nil {
		*exitCode = agentdomain.ExitError
		return err
	}
	if !removed {
		_, err = fmt.Fprintf(stdout, "%s has no saved sign-in in %s\n", name, sanitizer.Reveal(tokens.Path()))
		return err
	}
	_, err = fmt.Fprintf(stdout, "forgot the sign-in of %s; zest mcp login %s signs in again\n", name, name)
	return err
}
