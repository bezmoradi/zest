package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/bezmoradi/zest/configs"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type options struct {
	version     bool
	config      string
	print       bool
	auto        bool
	autoSet     bool
	readOnly    bool
	readOnlySet bool
	output      string
	model       string
	resume      string
	cont        bool
	clean       bool
	effort      string
	images      []string
	trace       bool
	isolateOptions
}

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

type wordedUsageError struct {
	usageError
	words []string
}

func usageOf(err error) error {
	return &wordedUsageError{usageError: usageError{err.Error()}, words: conversation.OwnWords(err)}
}

func (e *wordedUsageError) Unwrap() error { return e.usageError }

func (e *wordedUsageError) OwnWords() []string { return e.words }

func exactArgs(n int, msg string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) != n {
			return usageError{msg}
		}
		return nil
	}
}

func subcommandArgs(takes string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return nil
		}
		if near, ok := conversation.Closest(args[0], commandNames(cmd)); ok {
			return usageError{fmt.Sprintf("%s; did you mean `%s %s`?", takes, cmd.CommandPath(), near)}
		}
		return usageError{takes}
	}
}

func commandNames(cmd *cobra.Command) []string {
	var names []string
	for _, c := range cmd.Commands() {
		names = append(names, c.Name())
	}
	return names
}

func sendsRequests(cmd *cobra.Command) bool {
	return slices.Contains([]string{"zest", "zest acp", "zest config check", "zest key login", "zest key logout", "zest mcp list", "zest mcp login", "zest update"}, cmd.CommandPath())
}

func onlyShows(cmd *cobra.Command) bool {
	if version := cmd.Flags().Lookup("version"); version != nil && version.Value.String() == "true" {
		return true
	}
	return slices.Contains([]string{"zest agents list", "zest completion", "zest config check", "zest config get", "zest config path", "zest config show", "zest extension list", "zest key status", "zest mcp list", "zest permissions list", "zest sessions list", "zest skills list", "zest theme list", "zest version"}, cmd.CommandPath())
}

func newRootCommand(stdin io.Reader, stdout, stderr io.Writer, exitCode *int, kills *killSwitch) *cobra.Command {
	var opts options
	root := &cobra.Command{
		Use:           "zest [flags] [prompt]",
		Short:         "A minimalist coding agent for the terminal",
		Example:       "  zest \"explain what this project does\"\n  zest --print \"explain the last commit\"",
		Args:          cobra.ArbitraryArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if f := cmd.Flag("config"); f != nil && f.Changed && opts.config == "" {
				*exitCode = agentdomain.ExitUsage
				return needsValue("config")
			}
			if sendsRequests(cmd) && !opts.version {
				if err := configs.CheckProxy(os.Getenv); err != nil {
					*exitCode = agentdomain.ExitUsage
					return err
				}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.version {
				if len(args) > 0 {
					*exitCode = agentdomain.ExitUsage
					return usageError{"`zest --version` takes no arguments"}
				}
				_, err := fmt.Fprintf(stdout, "zest %s\n", zestVersion)
				return err
			}
			opts.isolateSet = cmd.Flags().Changed("isolate")
			opts.autoSet = cmd.Flags().Changed("autopilot")
			opts.readOnlySet = cmd.Flags().Changed("read-only")
			if cmd.Flags().Changed("resume") && opts.resume == "" {
				*exitCode = agentdomain.ExitUsage
				return needsValue("resume")
			}
			if err := modelEffortFlags(cmd.Flags().Changed, opts.model, opts.effort); err != nil {
				*exitCode = agentdomain.ExitUsage
				return err
			}
			if !opts.print {
				if cmd.Flags().Changed("output") {
					*exitCode = agentdomain.ExitUsage
					return usageError{"`--output` works only with `--print`"}
				}
				if cmd.Flags().Changed("image") {
					*exitCode = agentdomain.ExitUsage
					return usageError{"`--image` works only with `--print`; in the session, write @path or drop the file in"}
				}
				prompt := ""
				if len(args) > 0 {
					err := mistypedCommand(cmd, args)
					if err != nil {
						*exitCode = agentdomain.ExitUsage
						return err
					}
					if err = flagInPrompt(cmd, args); err != nil {
						*exitCode = agentdomain.ExitUsage
						return err
					}
					if prompt, err = readPrompt(args, stdin); err != nil {
						*exitCode = unreadInput(err)
						return err
					}
				}
				check := releaseCheckForInteractive(cmd.Context(), opts.config, stdin, stdout)
				defer check.finish()
				code, err := runInteractive(cmd.Context(), opts, prompt, check.notices(), stdin, stdout, stderr, kills)
				*exitCode = code
				return err
			}
			if err := flagInPrompt(cmd, args); err != nil {
				*exitCode = agentdomain.ExitUsage
				return err
			}
			prompt, err := readPrintPrompt(args, stdin, stderr)
			if err != nil {
				*exitCode = unreadInput(err)
				return err
			}
			code, err := runPrint(cmd.Context(), opts, prompt, stdout, stderr, kills)
			*exitCode = code
			return err
		},
	}
	root.SetUsageFunc(usageInBackticks(root.UsageFunc()))
	root.Flags().BoolVar(&opts.version, "version", false, "print Zest's version, as zest version does")
	root.SetIn(stdin)
	root.SetErr(stderr)
	root.PersistentFlags().StringVar(&opts.config, "config", "", "use this config file instead of the default one")
	load := func() (configs.Config, error) { return loadConfig(opts.config) }
	locate := func() (configs.Paths, error) { return configs.Locate(configSources(opts.config)) }
	flags := root.Flags()
	flags.SetInterspersed(false)
	flags.BoolVarP(&opts.print, "print", "p", false, "run once and print the final answer to stdout;\nthe prompt \"/review\" reviews your change,\nand \"/review <file>\" one file")
	flags.BoolVar(&opts.auto, "autopilot", false, autopilotUsage)
	flags.BoolVar(&opts.readOnly, "read-only", false, readOnlyUsage)
	flags.StringVar(&opts.output, "output", "text", "--print output format: text or jsonl")
	flags.StringVar(&opts.model, "model", "", "model to use (default: the config's model.id)")
	flags.StringVar(&opts.resume, "resume", "", "resume the session with this ID")
	flags.BoolVar(&opts.cont, "continue", false, "resume this folder's latest session")
	flags.BoolVar(&opts.clean, "clean", false, cleanUsage)
	flags.BoolVar(&opts.trace, "trace", false, traceUsage)
	flags.BoolVar(&opts.isolate, "isolate", false, isolateFlagUsage)
	flags.StringVar(&opts.effort, "effort", "", effortUsage())
	flags.StringArrayVar(&opts.images, "image", nil, "attach an image `file` to the --print prompt; repeatable")
	root.AddCommand(newVersionCommand())
	root.AddCommand(newCompletionCommand(stdout))
	root.AddCommand(newUpdateCommand(stdout, stderr, exitCode))
	root.AddCommand(newAgentsCommand(stdout, stderr, exitCode, load))
	root.AddCommand(newSkillsCommand(stdout, stderr, exitCode, load))
	root.AddCommand(newSessionsCommand(stdout, stderr, exitCode, load))
	sources := func() configs.Sources { return configSources(opts.config) }
	root.AddCommand(newKeyCommand(stdout, stderr, exitCode, load, sources))
	root.AddCommand(newConfigCommand(stdout, stderr, exitCode, load, locate, sources))
	root.AddCommand(newPermissionsCommand(stdout, stderr, exitCode, kills, load, sources))
	root.AddCommand(newMCPCommand(stdin, stdout, stderr, exitCode, kills, load, sources))
	root.AddCommand(newExtensionCommand(stdin, stdout, exitCode, load, sources))
	root.AddCommand(newThemeCommand(stdout, stderr, exitCode, load, sources))
	root.AddCommand(newACPCommand(stdin, stdout, stderr, exitCode, kills, load, sources))
	root.SetHelpCommand(newHelpCommand())
	root.SetFlagErrorFunc(flagError)
	help := root.HelpFunc()
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		nameSwitchesAlone(cmd.Flags())
		help(cmd, args)
	})
	return root
}

func usageInBackticks(write func(*cobra.Command) error) func(*cobra.Command) error {
	return func(cmd *cobra.Command) error {
		out := cmd.OutOrStderr()
		var usage bytes.Buffer
		cmd.SetOut(&usage)
		err := write(cmd)
		cmd.SetOut(out)
		if err != nil {
			return err
		}
		more := cmd.CommandPath() + " [command] --help"
		_, err = io.WriteString(out, strings.Replace(usage.String(), `"`+more+`"`, "`"+more+"`", 1))
		return err
	}
}

func nameSwitchesAlone(flags *pflag.FlagSet) {
	flags.VisitAll(func(f *pflag.Flag) {
		if f.Value.Type() == "bool" {
			f.Value = struct{ pflag.Value }{f.Value}
		}
	})
}

const mistypedCommandRunes = 6

func mistypedCommand(root *cobra.Command, args []string) error {
	names := slices.DeleteFunc(commandNames(root), func(name string) bool { return len(name) < mistypedCommandRunes })
	near, ok := conversation.Closest(args[0], names)
	if !ok || near == args[0] {
		return nil
	}
	if len(args) > 1 {
		if meant, _, err := root.Find([]string{near, args[1]}); err != nil || meant.Name() != args[1] {
			return nil
		}
	}
	return usageError{fmt.Sprintf("unknown command %q; did you mean `%s`?", args[0], near)}
}

func flagInPrompt(root *cobra.Command, args []string) error {
	if meansIt := root.ArgsLenAtDash() >= 0; meansIt {
		return nil
	}
	for _, word := range args {
		name, _, _ := strings.Cut(word, "=")
		if long, ok := strings.CutPrefix(name, "--"); ok && root.Flags().Lookup(long) != nil {
			return usageError{fmt.Sprintf("`%s` comes after the prompt, so it would be sent as text: put it before the prompt, or put `--` before a prompt that means it", name)}
		}
	}
	return nil
}

func unknownFlag(cmd *cobra.Command, unknown *pflag.NotExistError) error {
	var names []string
	cmd.Flags().VisitAll(func(f *pflag.Flag) { names = append(names, f.Name) })
	lists := fmt.Sprintf("`%s --help` lists them", cmd.CommandPath())
	if near, ok := conversation.Closest(unknown.GetSpecifiedName(), names); ok && unknown.GetSpecifiedShortnames() == "" {
		return usageError{fmt.Sprintf("%s; did you mean `--%s`? %s", unknown.Error(), near, lists)}
	}
	return usageError{unknown.Error() + "; " + lists}
}

func needsValue(flag string) error {
	switch flag {
	case "config":
		return usageError{"`--config` needs the path of a config file"}
	case "resume":
		return usageError{"`--resume` needs a session ID; `zest sessions list` shows them, and `--continue` resumes the latest here"}
	}
	return usageError{fmt.Sprintf("`--%s` needs a value", flag)}
}

func flagError(cmd *cobra.Command, err error) error {
	if invalid, ok := errors.AsType[*pflag.InvalidValueError](err); ok {
		flag := invalid.GetFlag()
		switch flag.Value.Type() {
		case "bool":
			return usageError{fmt.Sprintf("`--%s` takes true or false, not %q", flag.Name, invalid.GetValue())}
		case "int", "int64", "uint", "uint64":
			return usageError{fmt.Sprintf("`--%s` takes a whole number, not %q", flag.Name, invalid.GetValue())}
		}
		return usageError{fmt.Sprintf("`--%s` can't take %q", flag.Name, invalid.GetValue())}
	}
	if missing, ok := errors.AsType[*pflag.ValueRequiredError](err); ok {
		return needsValue(missing.GetFlag().Name)
	}
	if unknown, ok := errors.AsType[*pflag.NotExistError](err); ok {
		if short := unknown.GetSpecifiedShortnames(); short != "" && short[0] >= '0' && short[0] <= '9' {
			return usageError{fmt.Sprintf("-%s reads as a flag: put -- before a value that starts with -, as in `zest config set -- <key> -%s`", short, short)}
		}
		return unknownFlag(cmd, unknown)
	}
	return err
}

func newHelpCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "help [command]",
		Short:             "Help about any command",
		Long:              "`zest help config set` prints the help of `zest config set`, the same text as\n`zest config set --help`. A name that isn't a command is an error (exit code 2).",
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completeTopic,
		RunE: func(cmd *cobra.Command, args []string) error {
			topic, rest, err := cmd.Root().Find(args)
			if err != nil || len(rest) > 0 {
				return unknownTopic(topic, args, len(args)-len(rest))
			}
			topic.InitDefaultHelpFlag()
			return topic.Help()
		},
	}
}

func unknownTopic(parent *cobra.Command, args []string, known int) error {
	problem := fmt.Sprintf("unknown help topic %q", strings.Join(args, " "))
	near, ok := conversation.Closest(args[known], commandNames(parent))
	if !ok {
		return usageError{problem}
	}
	meant := slices.Concat(args[:known], []string{near}, args[known+1:])
	if _, rest, err := parent.Root().Find(meant); err != nil || len(rest) > 0 {
		meant = meant[:known+1]
	}
	return usageError{fmt.Sprintf("%s; did you mean `%s`?", problem, strings.Join(meant, " "))}
}

const maxPromptBytes = 1 << 20

var (
	errPromptNotUTF8 = usageError{"the prompt isn't valid UTF-8 text"}
	errNoPrompt      = usageError{"no prompt: pass it as an argument, or pipe it on stdin"}
)

func readPrompt(args []string, stdin io.Reader) (string, error) {
	if len(args) > 0 {
		return typedPrompt(args)
	}
	if isTerminal(stdin) {
		return "", errNoPrompt
	}
	data, err := readPiped(stdin, "the prompt on stdin")
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", errPromptNotUTF8
	}
	prompt := strings.TrimSpace(string(data))
	if prompt == "" {
		return "", errNoPrompt
	}
	return prompt, nil
}

func readPrintPrompt(args []string, stdin io.Reader, stderr io.Writer) (printPrompt, error) {
	if len(args) == 0 {
		text, err := readPrompt(args, stdin)
		return printPrompt{text: text}, err
	}
	typed, err := typedPrompt(args)
	if err != nil {
		return printPrompt{}, err
	}
	prompt := printPrompt{text: typed, typed: typed}
	if isTerminal(stdin) {
		return prompt, nil
	}
	input, arrived := firstInput(stdin, pipedInputWait)
	if !arrived {
		return prompt, printNotice(stderr, fmt.Sprintf("no input arrived on stdin within %d s; sending the prompt alone", int(pipedInputWait/time.Second)))
	}
	data, err := readPiped(input, "the input on stdin")
	if err != nil {
		return printPrompt{}, err
	}
	if !utf8.Valid(data) {
		return printPrompt{}, usageError{"the input on stdin isn't valid UTF-8 text"}
	}
	piped := strings.TrimRightFunc(string(data), unicode.IsSpace)
	if strings.TrimSpace(piped) == "" {
		return prompt, nil
	}
	prompt.text = typed + "\n\n" + piped
	return prompt, printNotice(stderr, fmt.Sprintf("added %s from stdin to the prompt", agentdomain.CountOf(len(piped), "byte", "bytes")))
}

const pipedInputWait = 3 * time.Second

type firstRead struct {
	data []byte
	err  error
}

func firstInput(stdin io.Reader, wait time.Duration) (io.Reader, bool) {
	got := make(chan firstRead, 1)
	go func() {
		buf := make([]byte, 1)
		for {
			n, err := stdin.Read(buf)
			if n > 0 || err != nil {
				got <- firstRead{data: buf[:n], err: err}
				return
			}
		}
	}()
	select {
	case r := <-got:
		rest := stdin
		if r.err != nil {
			rest = failedReader{err: r.err}
		}
		return io.MultiReader(bytes.NewReader(r.data), rest), true
	case <-time.After(wait):
		return nil, false
	}
}

type failedReader struct{ err error }

func (f failedReader) Read([]byte) (int, error) { return 0, f.err }

func typedPrompt(args []string) (string, error) {
	prompt := strings.Join(args, " ")
	if strings.TrimSpace(prompt) == "" {
		return "", usageError{"the prompt is empty"}
	}
	if !utf8.ValidString(prompt) {
		return "", errPromptNotUTF8
	}
	return prompt, nil
}

func unreadInput(err error) int {
	if _, usage := errors.AsType[usageError](err); usage {
		return agentdomain.ExitUsage
	}
	return agentdomain.ExitError
}

func readPiped(stdin io.Reader, what string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(stdin, maxPromptBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", what, err)
	}
	if len(data) > maxPromptBytes {
		return nil, usageError{fmt.Sprintf("%s is larger than %d MiB", what, maxPromptBytes>>20)}
	}
	return data, nil
}
