package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const completionLong = "The script lets Tab complete Zest's commands, options and values. Add your\n" +
	"shell's line to its startup file, such as ~/.zshrc, and open a new terminal.\n" +
	"\n" +
	"bash, below the line that loads bash-completion:\n" +
	"  `eval \"$(zest completion bash)\"`\n" +
	"zsh, below `autoload -U compinit && compinit`:\n" +
	"  `source <(zest completion zsh)`\n" +
	"fish:\n" +
	"  `zest completion fish | source`\n" +
	"PowerShell:\n" +
	"  `zest completion powershell | Out-String | Invoke-Expression`"

const moduleType = "wasm"

type completionScript struct {
	shell string
	write func(root *cobra.Command, w io.Writer) error
	after string
	add   string
}

var completionScripts = []completionScript{
	{
		shell: "bash",
		write: func(root *cobra.Command, w io.Writer) error { return root.GenBashCompletionV2(w, true) },
		after: "\n__start_zest()\n{\n",
		add: "    if [[ \"${COMP_WORDS[0]}\" == */* || \"${COMP_WORDS[*]}\" == *[\\`\\(\\)\\<\\>\\;\\|\\&]* ]]; then return; fi\n" +
			"    if ! declare -F _init_completion >/dev/null && ! declare -F _get_comp_words_by_ref >/dev/null; then return; fi\n" +
			"    if ! declare -F _filedir >/dev/null; then return; fi\n",
	},
	{
		shell: "zsh",
		write: func(root *cobra.Command, w io.Writer) error { return root.GenZshCompletion(w) },
		after: "\n_zest()\n{\n",
		add: "    if [[ \"${words[1]}\" == */* || \"${words[*]}\" == *[\\`\\(\\)\\<\\>\\;\\|\\&]* ]]; then return 1; fi\n" +
			"    if [[ \"${words[CURRENT]}\" == *[\\'\\\"\\\\]*=* ]]; then return 1; fi\n",
	},
	{
		shell: "fish",
		write: func(root *cobra.Command, w io.Writer) error { return root.GenFishCompletion(w, true) },
		after: "\n    set -l args (commandline -opc)\n",
		add: "    string match -q '*/*' -- $args[1]; and return\n" +
			"    test (count $args) -gt 1; and set args $args[1] (string escape -- $args[2..-1])\n",
	},
	{
		shell: "powershell",
		write: func(root *cobra.Command, w io.Writer) error { return root.GenPowerShellCompletionWithDesc(w) },
		after: "\n            $CursorPosition\n        )\n",
		add: "    if (\"$($CommandAst.CommandElements[0])\" -match '[/\\\\]') { return }\n" +
			"    if (\"$CommandAst\" -match '[`()<>;|&]') { return }\n",
	},
}

func newCompletionCommand(stdout io.Writer) *cobra.Command {
	var shells []string
	for _, script := range completionScripts {
		shells = append(shells, script.shell)
	}
	takes := "`zest completion` takes " + conversation.JoinOr(shells)
	return &cobra.Command{
		Use:       "completion <" + strings.Join(shells, "|") + ">",
		Short:     "Print a script that lets Tab complete Zest's commands",
		Long:      completionLong,
		ValidArgs: shells,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 || len(args) == 1 && slices.Contains(shells, args[0]) {
				return nil
			}
			if near, ok := conversation.Closest(args[0], shells); ok && len(args) == 1 {
				return usageError{fmt.Sprintf("%s; did you mean `zest completion %s`?", takes, near)}
			}
			return usageError{takes}
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			return completionScripts[slices.Index(shells, args[0])].print(cmd.Root(), stdout)
		},
	}
}

func (s completionScript) print(root *cobra.Command, w io.Writer) error {
	var script bytes.Buffer
	if err := s.write(root, &script); err != nil {
		return fmt.Errorf("making the %s script: %w", s.shell, err)
	}
	before, rest, found := strings.Cut(script.String(), s.after)
	if !found {
		return fmt.Errorf("the %s script no longer holds %q, where Zest adds what keeps Tab from running a part of the line", s.shell, s.after)
	}
	_, err := io.WriteString(w, before+s.after+s.add+rest)
	return err
}

func completeValues(root *cobra.Command) error {
	for _, cmd := range root.Commands() {
		cmd.CompletionOptions.SetDefaultShellCompDirective(cobra.ShellCompDirectiveNoFileComp)
	}
	extensions := firstArgument(extensionsThat(func(configs.Extension) bool { return true }))
	remoteServers := firstArgument(serversThat(configs.MCPServer.Remote))
	var problems []error
	for path, complete := range map[string]cobra.CompletionFunc{
		"config get":         firstArgument(settableKeys),
		"config unset":       firstArgument(settableKeys),
		"config set":         completeSetting,
		"config add":         completeListEntry,
		"config remove":      completeListEntry,
		"permissions add":    firstArgument(fixedWords(slices.Concat(ruleLists, []string{mcpList}))),
		"permissions remove": firstArgument(fixedWords(slices.Concat(ruleLists, []string{mcpList, extensionList}))),
		"permissions on":     firstArgument(fixedWords(append(askKindNames(), asks.Every))),
		"permissions off":    firstArgument(fixedWords(append(askKindNames(), asks.Every))),
		"mcp on":             firstArgument(serversThat(func(s configs.MCPServer) bool { return !s.Enabled })),
		"mcp off":            firstArgument(serversThat(func(s configs.MCPServer) bool { return s.Enabled })),
		"mcp login":          remoteServers,
		"mcp logout":         remoteServers,
		"extension add":      completeOneFile(moduleType),
		"extension pin":      extensions,
		"extension on":       firstArgument(extensionsThat(func(e configs.Extension) bool { return !e.Enabled })),
		"extension off":      firstArgument(extensionsThat(func(e configs.Extension) bool { return e.Enabled })),
		"extension clear":    extensions,
		"extension remove":   extensions,
		"sessions rm":        firstArgument(savedSessions),
		"theme add":          completeOneFile("json"),
		"theme use":          firstArgument(themesThat(func(theme tui.ThemeInfo, inUse bool) bool { return !inUse && theme.Problem == "" })),
		"theme remove":       firstArgument(themesThat(func(theme tui.ThemeInfo, inUse bool) bool { return !inUse && !theme.BuiltIn })),
	} {
		cmd, rest, err := root.Find(strings.Fields(path))
		if err != nil || len(rest) > 0 {
			problems = append(problems, conversation.OwnErrorf("there is no command `zest %s` for Tab to complete", path))
			continue
		}
		cmd.ValidArgsFunction = complete
	}
	for _, value := range []struct {
		path, flag string
		complete   cobra.CompletionFunc
	}{
		{"", "config", completeFile},
		{"", "output", anyArgument(fixedWords(printOutputs))},
		{"", "effort", anyArgument(effortLevels)},
		{"", "model", anyArgument(fixedWords(nil))},
		{"", "resume", anyArgument(savedSessions)},
		{"acp", "effort", anyArgument(effortLevels)},
		{"extension pin", "copy", completeFileOf(moduleType)},
	} {
		cmd, _, err := root.Find(strings.Fields(value.path))
		if err == nil {
			err = cmd.RegisterFlagCompletionFunc(value.flag, value.complete)
		}
		if err != nil {
			problems = append(problems, conversation.OwnErrorf("completing the values of `--%s`: %w", value.flag, err))
		}
	}
	return errors.Join(problems...)
}

type offeredWords func(cmd *cobra.Command) []string

func fixedWords(words []string) offeredWords {
	return func(*cobra.Command) []string { return words }
}

func anyArgument(words offeredWords) cobra.CompletionFunc {
	return func(cmd *cobra.Command, _ []string, typed string) ([]string, cobra.ShellCompDirective) {
		return offer(words(cmd), typed)
	}
}

func firstArgument(words offeredWords) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return offer(nil, typed)
		}
		return offer(words(cmd), typed)
	}
}

func offer(words []string, typed string) ([]string, cobra.ShellCompDirective) {
	var offered []string
	for _, word := range words {
		if strings.HasPrefix(word, typed) {
			offered = append(offered, word)
		}
	}
	return offered, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveKeepOrder
}

func completeFile(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveDefault
}

func completeFileOf(kind string) cobra.CompletionFunc {
	return func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return []string{kind}, cobra.ShellCompDirectiveFilterFileExt
	}
}

func completeOneFile(kind string) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return offer(nil, typed)
		}
		return completeFileOf(kind)(cmd, args, typed)
	}
}

func completeTopic(cmd *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
	parent, rest, err := cmd.Root().Find(args)
	if noTopic := err != nil || len(rest) > 0; noTopic {
		return offer(nil, typed)
	}
	var topics []string
	for _, topic := range parent.Commands() {
		if topic.IsAvailableCommand() {
			topics = append(topics, cobra.CompletionWithDesc(topic.Name(), topic.Short))
		}
	}
	return offer(topics, typed)
}

func completeSetting(cmd *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
	switch {
	case len(args) == 0:
		return offer(settableKeys(cmd), typed)
	case len(args) == 1 && args[0] == shellKey:
		return completeFile(cmd, args, typed)
	case len(args) == 1 && strings.HasSuffix(args[0], ".effort"):
		return offer(effortsOfKey(args[0])(cmd), typed)
	case len(args) == 1:
		return offer(configs.KeyChoices(typedSources(cmd), args[0]), typed)
	}
	return offer(nil, typed)
}

func completeListEntry(_ *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
	switch {
	case len(args) == 0:
		return offer(append(configs.ListKeys(), configs.AskKindsKey), typed)
	case len(args) == 1 && args[0] == configs.AskKindsKey:
		return offer(askKindNames(), typed)
	}
	return offer(nil, typed)
}

func askKindNames() []string {
	var names []string
	for _, kind := range asks.All() {
		names = append(names, kind.Name())
	}
	return names
}

func typedSources(cmd *cobra.Command) configs.Sources {
	return configSources(cmd.Flag("config").Value.String())
}

func settableKeys(cmd *cobra.Command) []string {
	return configs.SettableKeys(typedSources(cmd))
}

func fromConfig(words func(cmd *cobra.Command, cfg configs.Config) []string) offeredWords {
	return func(cmd *cobra.Command) []string {
		cfg, err := configs.Load(typedSources(cmd))
		if nothingToOffer := err != nil; nothingToOffer {
			return nil
		}
		return words(cmd, cfg)
	}
}

func serversThat(fit func(configs.MCPServer) bool) offeredWords {
	return fromConfig(func(_ *cobra.Command, cfg configs.Config) []string {
		var names []string
		for _, server := range cfg.MCPServers {
			if fit(server) {
				names = append(names, server.Name)
			}
		}
		return names
	})
}

func extensionsThat(fit func(configs.Extension) bool) offeredWords {
	return fromConfig(func(_ *cobra.Command, cfg configs.Config) []string {
		var names []string
		for _, extension := range cfg.User.Extensions {
			if fit(extension) {
				names = append(names, extension.Name)
			}
		}
		return names
	})
}

func effortsOfKey(key string) offeredWords {
	return fromConfig(func(_ *cobra.Command, cfg configs.Config) []string {
		for _, name := range providerNames(cfg) {
			wiring, _ := wiringNamed(name)
			if key != "provider."+name+".effort" {
				continue
			}
			if name == cfg.Provider {
				return wiringOf(cfg).efforts(cfg.Model)
			}
			return wiring.efforts("")
		}
		return nil
	})
}

var effortLevels = fromConfig(func(cmd *cobra.Command, cfg configs.Config) []string {
	model := cmd.Flag("model").Value.String()
	if model == "" {
		model = cfg.Model
	}
	return wiringOf(cfg).efforts(model)
})

func savedSessions(cmd *cobra.Command) []string {
	paths, err := configs.Locate(typedSources(cmd))
	if nothingToOffer := err != nil; nothingToOffer {
		return nil
	}
	ids, err := jsonl.SavedIDs(paths.Sessions())
	if nothingToOffer := err != nil; nothingToOffer {
		return nil
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	return ids
}
