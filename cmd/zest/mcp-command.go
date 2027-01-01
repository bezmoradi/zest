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
	keydomain "github.com/bezmoradi/zest/internal/core/keys/domain"
)

const (
	secretPrompt     = "Client secret (input is hidden; press Enter if the client has none): "
	descriptionWidth = 100
	mcpOnLong        = "`zest mcp on` starts a server of your config file again that `zest mcp off`\n" +
		"turned off. It applies when Zest starts, or with `/reload` or `/new` in one that\n" +
		"is open. It takes mcp.servers.<server>.enabled out of the file."
	mcpOffLong = "`zest mcp off` keeps a server in your config file without starting it or\n" +
		"connecting to it. It applies when Zest starts, or with `/reload` or `/new` in one\n" +
		"that is open. It sets mcp.servers.<server>.enabled = false, and keeps the\n" +
		"server's sign-in and the tools you always allow."
)

func newMCPCommand(stdin io.Reader, stdout, stderr io.Writer, exitCode *int, kills *killSwitch, load configLoader, sources func() configs.Sources) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "List MCP servers, turn one on or off, or sign in to a remote one",
		Long: "MCP servers come only from [mcp.servers.<name>] tables in your config file,\n" +
			"never from the project. `zest --isolate` starts none of them. The model reaches\n" +
			"their tools through one toolbox tool, which lists, searches, opens and calls\n" +
			"them; a call asks first, as a direct call of that tool would.\n" +
			"\n" +
			"To add a server, or remove one by its name:\n" +
			"  zest config add mcp.servers '{name = \"files\", command = \"files-mcp\"}'\n" +
			"  zest config remove mcp.servers files\n" +
			"\n" +
			"To keep a server in the file without starting it, turn it off:\n" +
			"  zest mcp off files",
		Args: subcommandArgs("`zest mcp` takes list, on <server>, off <server>, login <server> or logout <server>"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "Start each MCP server, and show whether it connected and its tools",
		Args:  exactArgs(0, "`zest mcp list` takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listMCP(cmd.Context(), stdout, stderr, exitCode, kills, load)
		},
	})
	for _, on := range []bool{true, false} {
		short, long := "Turn an MCP server on, so Zest starts it again", mcpOnLong
		if !on {
			short, long = "Turn an MCP server off, so Zest doesn't start it", mcpOffLong
		}
		cmd.AddCommand(&cobra.Command{
			Use:   onOff(on) + " <server>",
			Short: short,
			Long:  long,
			Args:  exactArgs(1, fmt.Sprintf("`zest mcp %s` takes the name of one server", onOff(on))),
			RunE: func(cmd *cobra.Command, args []string) error {
				return turnMCP(cmd.Context(), args[0], on, stdout, exitCode, sources())
			},
		})
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "login <server>",
		Short: "Sign in to a remote MCP server in your browser and save the tokens",
		Args:  exactArgs(1, "`zest mcp login` takes the name of one remote server"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return loginMCP(cmd.Context(), args[0], stdin, stdout, stderr, exitCode, load)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "logout <server>",
		Short: "Forget the saved sign-in of a remote MCP server",
		Args:  exactArgs(1, "`zest mcp logout` takes the name of one remote server"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return logoutMCP(cmd.Context(), args[0], stdout, exitCode, load)
		},
	})
	return cmd
}

func turnMCP(ctx context.Context, name string, on bool, stdout io.Writer, exitCode *int, src configs.Sources) error {
	sanitizer := newSanitizer()
	change, err := configs.TurnMCPServer(ctx, src, name, on)
	if err != nil {
		*exitCode = configWriteExit(err)
		return errors.New(sanitizer.Reveal(err.Error()))
	}
	if !change.Wrote {
		_, err = fmt.Fprintf(stdout, "%s is already %s; nothing was written.\n", name, onOff(on))
		return err
	}
	_, err = fmt.Fprintf(stdout, "Turned %s %s in %s; this applies when Zest starts, or with `/reload` or `/new` in one that is open.\n", name, onOff(on), sanitizer.Reveal(change.Path))
	return err
}

func listMCP(ctx context.Context, stdout, stderr io.Writer, exitCode *int, kills *killSwitch, load configLoader) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	sanitizer := newSanitizer()
	if len(cfg.MCPServers) == 0 {
		_, err := fmt.Fprintf(stdout, "no MCP servers in %s; `%s mcp.servers '{name = \"…\", command = \"…\"}'` adds one, or with url = \"…\" a remote one\n", sanitizer.Reveal(cfg.Paths.UserConfig()), sanitizer.Reveal(configCommand(cfg, "add")))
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
	states := map[string]mcp.State{}
	for _, state := range client.States() {
		states[state.Server.Name] = state
	}
	for _, server := range cfg.MCPServers {
		name := server.Name
		if !server.Enabled {
			fmt.Fprintf(&b, "%s: turned off; `zest mcp on %s` turns it on\n", name, name)
			continue
		}
		state := states[name]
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
		text += "…"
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
	if key, ok := conversation.SignInKey(server.Headers); ok {
		return usageError{fmt.Sprintf("the MCP server %s signs in with the key in the environment variable %s, which its %s header sends, so it has no sign-in in the browser; to sign in there instead, take %[3]s out of mcp.servers.%[1]s.headers", name, key.Variable, key.Name)}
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
		return usageError{missing.Error() + ". If you registered the app there, add this line to [" + missing.Setting() + "] in " + sanitizer.Reveal(cfg.Paths.UserConfig()) + fmt.Sprintf(" and run `zest mcp login %s` again:\nissuer = ", name) + configs.Quote(missing.Named)}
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
		tty, err := openTerminal("`zest mcp login` reads the client secret from a terminal", ", or pipe the secret to it")
		if err != nil {
			return "", err
		}
		secret, err := readHidden(ctx, tty, secretPrompt)
		if cerr := tty.Close(); cerr != nil {
			return "", errors.Join(err, fmt.Errorf("closing the terminal: %w", cerr))
		}
		if errors.Is(err, errLineFull) {
			return "", usageError{err.Error() + "; nothing was stored. Pipe a secret this long to `zest mcp login` instead"}
		}
		return secret, err
	}
	data, err := io.ReadAll(io.LimitReader(stdin, keydomain.MaxClientSecretBytes+1))
	if err != nil {
		return "", fmt.Errorf("reading the client secret from stdin: %w", err)
	}
	if err := keydomain.CheckClientSecretLength(string(data)); err != nil {
		return "", err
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
	_, err = fmt.Fprintf(stdout, "forgot the sign-in of %s; `zest mcp login %s` signs in again\n", name, name)
	return err
}
