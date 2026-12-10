package main

import (
	"io"
	"strings"

	"github.com/spf13/cobra"
)

const (
	exitSuccess     = 0
	exitError       = 1
	exitUsage       = 2
	exitInterrupted = 130
)

type options struct {
	print  bool
	yes    bool
	output string
	model  string
}

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func newRootCommand(stdin io.Reader, stdout, stderr io.Writer, exitCode *int) *cobra.Command {
	var opts options
	root := &cobra.Command{
		Use:           "zest [flags] [prompt]",
		Short:         "A small coding agent for the terminal",
		Long:          "Zest sends your request to Claude, which works in the current folder through a bash tool.\nEvery command is shown and needs your approval before it runs, unless you pass --yes.",
		Args:          cobra.ArbitraryArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !opts.print {
				if len(args) == 0 {
					return cmd.Help()
				}
				return usageError{"the interactive session isn't built yet; run zest --print \"<prompt>\""}
			}
			prompt, err := readPrompt(args, stdin)
			if err != nil {
				return err
			}
			code, err := runPrint(cmd.Context(), opts, prompt, stdout, stderr)
			*exitCode = code
			return err
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	flags := root.Flags()
	flags.BoolVarP(&opts.print, "print", "p", false, "run once and print the final answer to stdout")
	flags.BoolVar(&opts.yes, "yes", false, "approve every tool call for this invocation (the model can then run any command as you)")
	flags.StringVar(&opts.output, "output", "text", "output format with --print: text or jsonl")
	flags.StringVar(&opts.model, "model", "", "model for this invocation (default claude-opus-5-5)")
	root.AddCommand(newVersionCommand())
	return root
}

const maxPromptBytes = 1 << 20

func readPrompt(args []string, stdin io.Reader) (string, error) {
	if len(args) > 0 {
		prompt := strings.Join(args, " ")
		if strings.TrimSpace(prompt) == "" {
			return "", usageError{"the prompt is empty"}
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
	return prompt, nil
}
