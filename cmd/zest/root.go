package main

import (
	"io"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

type options struct {
	config string
	print  bool
	yes    bool
	output string
	model  string
	resume string
	cont   bool
	accept bool
	isolateOptions
	evalOff evalOff
}

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func newRootCommand(stdin io.Reader, stdout, stderr io.Writer, exitCode *int, kills *killSwitch) *cobra.Command {
	var opts options
	root := &cobra.Command{
		Use:           "zest [flags] [prompt]",
		Short:         "A small coding agent for the terminal",
		Long:          "Zest sends your request to Claude, which works in the current folder through two tools: bash runs commands and edit changes files.\nZest shows each call and asks before it runs, unless the allowlist, --accept-edits, --isolate or --yes lets it run without asking.",
		Args:          cobra.ArbitraryArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if f := cmd.Flag("config"); f != nil && f.Changed && opts.config == "" {
				*exitCode = agentdomain.ExitUsage
				return usageError{"--config needs the path of a config file"}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.isolateSet = cmd.Flags().Changed("isolate")
			if cmd.Flags().Changed("resume") && opts.resume == "" {
				*exitCode = agentdomain.ExitUsage
				return usageError{"--resume needs a session ID; zest sessions list shows them"}
			}
			if !opts.print {
				if cmd.Flags().Changed("output") {
					*exitCode = agentdomain.ExitUsage
					return usageError{"--output works only with --print"}
				}
				if cmd.Flags().Changed("eval-off") {
					*exitCode = agentdomain.ExitUsage
					return usageError{"--eval-off works only with --print"}
				}
				prompt := ""
				if len(args) > 0 {
					var err error
					if prompt, err = readPrompt(args, stdin); err != nil {
						*exitCode = agentdomain.ExitUsage
						return err
					}
				}
				check := releaseCheckForInteractive(cmd.Context(), opts.config, stdin, stdout)
				defer check.finish()
				code, err := runInteractive(cmd.Context(), opts, prompt, check.notices(), stdin, stdout, stderr, kills)
				*exitCode = code
				return err
			}
			prompt, err := readPrompt(args, stdin)
			if err != nil {
				return err
			}
			code, err := runPrint(cmd.Context(), opts, prompt, stdout, stderr, kills)
			*exitCode = code
			return err
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.PersistentFlags().StringVar(&opts.config, "config", "", "use this config file instead of config.toml in Zest's config folder")
	load := func() (configs.Config, error) { return loadConfig(opts.config) }
	locate := func() (configs.Paths, error) { return configs.Locate(configSources(opts.config)) }
	flags := root.Flags()
	flags.BoolVarP(&opts.print, "print", "p", false, "run once and print the final answer to stdout")
	flags.BoolVar(&opts.yes, "yes", false, "approve every tool call for this invocation (the model can then run any command as you)")
	flags.StringVar(&opts.output, "output", "text", "output format with --print: text or jsonl")
	flags.StringVar(&opts.model, "model", "", "model for this invocation (default claude-opus-5-5)")
	flags.StringVar(&opts.resume, "resume", "", "resume the session with this ID")
	flags.BoolVar(&opts.cont, "continue", false, "resume the latest session for the current folder")
	flags.BoolVar(&opts.accept, "accept-edits", false, acceptEditsUsage)
	flags.BoolVar(&opts.isolate, "isolate", false, isolateFlagUsage)
	addEvalOffFlag(flags, &opts.evalOff)
	root.AddCommand(newVersionCommand())
	root.AddCommand(newUpdateCommand(stdout, stderr, exitCode))
	root.AddCommand(newSessionsCommand(stdout, stderr, exitCode, load))
	sources := func() configs.Sources { return configSources(opts.config) }
	root.AddCommand(newKeyCommand(stdout, exitCode, load))
	root.AddCommand(newConfigCommand(stdout, exitCode, load, locate, sources))
	root.AddCommand(newSetupCommand(exitCode, load, sources))
	return root
}

const maxPromptBytes = 1 << 20

var errPromptNotUTF8 = usageError{"the prompt isn't valid UTF-8 text"}

func readPrompt(args []string, stdin io.Reader) (string, error) {
	if len(args) > 0 {
		prompt := strings.Join(args, " ")
		if strings.TrimSpace(prompt) == "" {
			return "", usageError{"the prompt is empty"}
		}
		if !utf8.ValidString(prompt) {
			return "", errPromptNotUTF8
		}
		return prompt, nil
	}
	if isTerminal(stdin) {
		return "", usageError{"no prompt: pass it as an argument, or pipe it on stdin"}
	}
	data, err := io.ReadAll(io.LimitReader(stdin, maxPromptBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxPromptBytes {
		return "", usageError{"the prompt on stdin is larger than 1 MiB"}
	}
	prompt := strings.TrimSpace(string(data))
	if prompt == "" {
		return "", usageError{"no prompt: pass it as an argument, or pipe it on stdin"}
	}
	if !utf8.ValidString(prompt) {
		return "", errPromptNotUTF8
	}
	return prompt, nil
}
