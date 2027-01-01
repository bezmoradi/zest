package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/classifiers/shellparse"
	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/frontends/parts"
	"github.com/bezmoradi/zest/internal/adapters/keys/env"
	"github.com/bezmoradi/zest/internal/adapters/keys/file"
	"github.com/bezmoradi/zest/internal/adapters/keys/signin"
	"github.com/bezmoradi/zest/internal/adapters/loggers/otel"
	"github.com/bezmoradi/zest/internal/adapters/providers/responses"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type configLoader func() (configs.Config, error)

type configLocator func() (configs.Paths, error)

func configSources(path string) configs.Sources {
	return configs.Sources{
		Getenv:           os.Getenv,
		File:             path,
		Providers:        providerDecoders(),
		Server:           serverDecoder,
		KeySources:       keySourceNames,
		TelemetrySecrets: otel.SecretVariables,
		OwnTools:         ownToolNames(),
		CheckItem:        func(name string) error { return screen.CheckScriptName(name, parts.Items()) },
		OwnKeys:          ownKeys(),
		CheckKeys:        checkKeys,
		UnsetCommand:     func(key string) string { return unsetCommand(path, key) },
		Startable:        startableAfter,
	}
}

func unsetCommand(path, key string) string {
	return configCommand(configs.Config{Paths: configs.Paths{File: path}}, "unset") + " " + execution.CommandLine([]string{key})
}

func configCommand(cfg configs.Config, verb string) string {
	return "zest config " + configWords(cfg, verb)
}

func configWords(cfg configs.Config, verb string) string {
	return strings.TrimSpace(verb + " " + configFlag(cfg))
}

func configFlag(cfg configs.Config) string {
	if cfg.Paths.File == "" {
		return ""
	}
	return execution.CommandLine([]string{"--config", cfg.Paths.File}) + " "
}

func loadConfig(path string) (configs.Config, error) {
	return configs.Load(configSources(path))
}

func keySourceNames(provider string) []string {
	names := []string{file.New("", "").Source(), env.New("").Source(), keychainSource}
	if provider == responses.OpenAI.Name {
		names = append(names, signin.ChatGPTSource)
	}
	return names
}

func newConfigCommand(stdout, stderr io.Writer, exitCode *int, load configLoader, locate configLocator, sources func() configs.Sources) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Show, locate, check, read or change the config file",
		Long:  "Zest reads one config file: config.toml in its config folder, or the file\n`--config` names. It never reads config from the project.",
		Args:  subcommandArgs("`zest config` takes show, path, check, get, set, unset, add or remove"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "show",
		Short: "Print the effective config, defaults filled in, secrets left out",
		Args:  exactArgs(0, "`zest config show` takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return showConfig(cmd.Context(), stdout, exitCode, load)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "path",
		Short: "Print the config file and the folders Zest uses",
		Args:  exactArgs(0, "`zest config path` takes no arguments"),
		RunE: func(*cobra.Command, []string) error {
			return configPaths(stdout, exitCode, locate)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "check",
		Short: "Check the config file, risky allowlist entries and the model ID",
		Long: "`zest config check` loads the config file, its theme and the extensions that\n" +
			"are on as starting Zest does, checks that shell.executable is bash and lies\n" +
			"outside the current folder and that explore.model and builder.model are models\n" +
			"of the provider, warns about risky allowlist entries, and checks model.id with\n" +
			"one request for the provider's model list and against the models of the other\n" +
			"providers.",
		Args: exactArgs(0, "`zest config check` takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return checkConfig(cmd.Context(), stdout, exitCode, load)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set one key in the config file",
		Long: "`zest config set` sets one key that `zest config show` lists and that holds one\n" +
			"value, such as model.id or agent.max_run_cost_usd. The new value must pass the\n" +
			"same checks as loading, a new ui.theme must load as starting Zest loads it, a\n" +
			"new shell.executable must be bash and lie outside the current folder, and a new\n" +
			"explore.model, builder.model or provider.name must leave explore.model and\n" +
			"builder.model models of the provider, or nothing is written. When another key\n" +
			"is already wrong, a correct value is saved all the same, with a warning that\n" +
			"names what is still wrong. It also warns when model.id is a model of another\n" +
			"provider. Put -- before a value that starts with -.",
		Example: "  zest config set model.id claude-sonnet-5-6\n" +
			"  zest config set agent.max_run_cost_usd 5",
		Args: exactArgs(2, "`zest config set` takes a key and a value, such as `zest config set model.id claude-sonnet-5-6`"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return setConfig(cmd.Context(), stdout, stderr, exitCode, sources(), args[0], args[1])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:     "get <key>",
		Short:   "Print the effective value of one key",
		Long:    "`zest config get` prints the value of one key that `zest config set` takes,\nafter defaults, the file and the environment, as `zest config show` prints it.",
		Example: "  zest config get model.id",
		Args:    exactArgs(1, "`zest config get` takes a key, such as `zest config get model.id`"),
		RunE: func(_ *cobra.Command, args []string) error {
			return getConfig(stdout, exitCode, sources(), args[0])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "unset <key>",
		Short: "Remove one key from the config file, so its default applies",
		Long: "`zest config unset` removes one key that `zest config set` takes from the\n" +
			"config file, keeping every other byte, so its default applies again. A key that\n" +
			"isn't set leaves the file as it is. The new file must pass the same checks as\n" +
			"loading, except that a key which was wrong before may stay wrong, with a\n" +
			"warning that names it, and without provider.name explore.model and\n" +
			"builder.model must be models of the default provider, or nothing is written.",
		Example: "  zest config unset agent.max_run_cost_usd",
		Args:    exactArgs(1, "`zest config unset` takes a key, such as `zest config unset model.id`"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return unsetConfig(cmd.Context(), stdout, stderr, exitCode, sources(), args[0])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "add <list-key> <entry>",
		Short: "Add one entry to a list in the config file",
		Long: "`zest config add` adds one entry to a list key, keeping every other byte of the\n" +
			"file. permissions.allow, permissions.deny and permissions.ask take a command,\n" +
			"such as 'npm test', or 'npm *' for every npm command. permissions.autopilot_asks\n" +
			"takes a kind of question, such as publish. hooks, tools,\n" +
			"permissions.allow_mcp_tools, permissions.allow_extension_tools and mcp.servers\n" +
			"take one TOML inline table, such as '{event = \"turn_end\", command = [\"make\",\n" +
			"\"check\"]}'; an mcp.servers entry also holds the server's name = \"…\". The new\n" +
			"file must pass the same checks as loading, or nothing is written.\n" +
			"telemetry.headers holds secrets: edit it by hand.",
		Example: "  zest config add permissions.allow 'npm test'\n" +
			"  zest config add mcp.servers '{name = \"files\", command = \"files-mcp\"}'",
		Args: exactArgs(2, "`zest config add` takes a list key and an entry, such as `zest config add permissions.allow 'npm test'`"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return addConfig(cmd.Context(), stdout, stderr, exitCode, sources(), args[0], args[1])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "remove <list-key> <entry|name|number>",
		Short: "Remove one entry from a list in the config file",
		Long: "`zest config remove` removes one entry from a list key, keeping every other\n" +
			"byte of the file. Name the entry as `zest config add` takes it for the\n" +
			"permissions lists, by its name for permissions.autopilot_asks, tools,\n" +
			"permissions.allow_mcp_tools, permissions.allow_extension_tools and mcp.servers,\n" +
			"or by its number as `zest config show` lists it, counting from 1. A kind of\n" +
			"question has no number. The new file must pass the same checks as loading, or\n" +
			"nothing is written.",
		Example: "  zest config remove permissions.allow 'npm test'\n" +
			"  zest config remove mcp.servers files",
		Args: exactArgs(2, "`zest config remove` takes a list key and an entry, such as `zest config remove permissions.allow 'npm test'` or `zest config remove hooks 1`"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return removeConfig(cmd.Context(), stdout, stderr, exitCode, sources(), args[0], args[1])
		},
	})
	return cmd
}

type askSwitch struct {
	to            func(asks.Set) asks.Set
	done, already string
}

func askSwitchOf(name string, on bool) (askSwitch, error) {
	if name == asks.Every {
		return everyKindSwitch(on), nil
	}
	kind, err := configs.AskKind(name)
	if err != nil {
		return askSwitch{}, err
	}
	return kindSwitch(kind, on), nil
}

func kindSwitch(kind asks.Kind, on bool) askSwitch {
	if on {
		return askSwitch{
			to:      func(inForce asks.Set) asks.Set { return inForce.With(kind) },
			done:    "autopilot now asks about " + kind.Label(),
			already: kind.Name() + " is already on",
		}
	}
	return askSwitch{
		to:      func(inForce asks.Set) asks.Set { return inForce.Without(kind) },
		done:    "autopilot no longer asks about " + kind.Label(),
		already: kind.Name() + " is already off",
	}
}

func everyKindSwitch(on bool) askSwitch {
	every := fmt.Sprintf("all %d kinds", len(asks.All()))
	if on {
		return askSwitch{
			to:      func(asks.Set) asks.Set { return asks.All() },
			done:    "autopilot now asks about " + every,
			already: every + " are already on",
		}
	}
	return askSwitch{
		to:      func(asks.Set) asks.Set { return asks.Set{} },
		done:    "autopilot no longer asks about any kind",
		already: every + " are already off",
	}
}

func switchAskKind(ctx context.Context, stdout, stderr io.Writer, exitCode *int, src configs.Sources, name string, on bool) error {
	kind, err := configs.AskKind(name)
	if err != nil {
		*exitCode = configWriteExit(err)
		return errors.New(newSanitizer().Reveal(err.Error()))
	}
	return switchAsks(ctx, stdout, stderr, exitCode, src, kindSwitch(kind, on))
}

func switchAsks(ctx context.Context, stdout, stderr io.Writer, exitCode *int, src configs.Sources, turned askSwitch) error {
	sanitizer := newSanitizer()
	change, err := configs.SetAskKinds(ctx, src, turned.to)
	if err != nil {
		*exitCode = configWriteExit(err)
		return errors.New(sanitizer.Reveal(err.Error()))
	}
	if !change.Wrote {
		_, err = fmt.Fprintf(stdout, "%s, so nothing was written\n", turned.already)
		return err
	}
	if _, err = fmt.Fprintf(stdout, "%s, in %s\n", turned.done, sanitizer.Reveal(change.Path)); err != nil {
		return err
	}
	return printSavedWarnings(stderr, sanitizer, src, configs.AskKindsKey)
}

func addConfig(ctx context.Context, stdout, stderr io.Writer, exitCode *int, src configs.Sources, key, value string) error {
	if key == configs.AskKindsKey {
		return switchAskKind(ctx, stdout, stderr, exitCode, src, value, true)
	}
	sanitizer := newSanitizer()
	change, err := configs.AddListEntry(ctx, src, key, value)
	if err != nil {
		*exitCode = configWriteExit(err)
		return errors.New(sanitizer.Reveal(err.Error()))
	}
	if _, err := fmt.Fprintf(stdout, "Added %s to %s in %s.\n", sanitizer.Reveal(change.Entry), key, sanitizer.Reveal(change.Path)); err != nil {
		return err
	}
	if err := printWarning(stderr, sanitizer, change.Warning); err != nil {
		return err
	}
	return printSavedWarnings(stderr, sanitizer, src, key)
}

func removeConfig(ctx context.Context, stdout, stderr io.Writer, exitCode *int, src configs.Sources, key, which string) error {
	if key == configs.AskKindsKey {
		return switchAskKind(ctx, stdout, stderr, exitCode, src, which, false)
	}
	sanitizer := newSanitizer()
	change, err := configs.RemoveListEntry(ctx, src, key, which)
	if err != nil {
		*exitCode = configWriteExit(err)
		return errors.New(sanitizer.Reveal(err.Error()))
	}
	if _, err := fmt.Fprintf(stdout, "Removed %s from %s in %s.\n", sanitizer.Reveal(change.Entry), key, sanitizer.Reveal(change.Path)); err != nil {
		return err
	}
	if err := printWarning(stderr, sanitizer, change.Warning); err != nil {
		return err
	}
	return printSavedWarnings(stderr, sanitizer, src, key)
}

func getConfig(stdout io.Writer, exitCode *int, src configs.Sources, key string) error {
	sanitizer := newSanitizer()
	s, err := configs.GetValue(src, key)
	if err != nil {
		*exitCode = configWriteExit(err)
		return errors.New(sanitizer.Reveal(err.Error()))
	}
	_, err = fmt.Fprintln(stdout, settingText(s, sanitizer))
	return err
}

func unsetConfig(ctx context.Context, stdout, stderr io.Writer, exitCode *int, src configs.Sources, key string) error {
	sanitizer := newSanitizer()
	change, err := configs.UnsetValue(ctx, src, key)
	if err != nil {
		*exitCode = configWriteExit(err)
		return errors.New(sanitizer.Reveal(err.Error()))
	}
	if !change.Wrote {
		_, err = fmt.Fprintf(stdout, "%s isn't set in %s, so nothing was written.\n", key, sanitizer.Reveal(change.Path))
		return err
	}
	if _, err = fmt.Fprintf(stdout, "Removed %s from %s.\n", key, sanitizer.Reveal(change.Path)); err != nil {
		return err
	}
	return printSavedWarnings(stderr, sanitizer, src, key)
}

func printSavedWarnings(stderr io.Writer, sanitizer contracts.Sanitizer, src configs.Sources, key string) error {
	wrong, foreign := savedWarnings(src, key)
	for _, warning := range []error{wrong, foreign} {
		if warning == nil {
			continue
		}
		if err := printWarning(stderr, sanitizer, warning.Error()); err != nil {
			return err
		}
	}
	return nil
}

func printWarning(stderr io.Writer, sanitizer contracts.Sanitizer, text string) error {
	if text == "" {
		return nil
	}
	return printNotice(stderr, "warning: "+sanitizer.Reveal(text))
}

func settingText(s configs.Setting, sanitizer contracts.Sanitizer) string {
	switch {
	case s.Value == "":
		return "(" + sanitizer.Reveal(s.Note) + ")"
	case s.Note == "":
		return sanitizer.Reveal(s.Value)
	}
	return sanitizer.Reveal(s.Value) + " (" + sanitizer.Reveal(s.Note) + ")"
}

func setConfig(ctx context.Context, stdout, stderr io.Writer, exitCode *int, src configs.Sources, key, value string) error {
	sanitizer := newSanitizer()
	paths, err := configs.Locate(src)
	if err != nil {
		*exitCode = agentdomain.ExitUsage
		return err
	}
	if err := valueWorks(ctx, paths, key, value); err != nil {
		*exitCode = agentdomain.ExitUsage
		return err
	}
	change, err := configs.SetValue(ctx, src, key, value)
	if err != nil {
		*exitCode = configWriteExit(err)
		return errors.New(sanitizer.Reveal(err.Error()))
	}
	if _, err = fmt.Fprintf(stdout, "Set %s = %s in %s.\n", key, sanitizer.Reveal(change.Literal), sanitizer.Reveal(change.Path)); err != nil {
		return err
	}
	return printSavedWarnings(stderr, sanitizer, src, key)
}

func valueWorks(ctx context.Context, paths configs.Paths, key, value string) error {
	var err error
	switch {
	case key == themeKey && configs.ValidThemeName(value):
		_, err = loadTheme(newThemeFiles(paths), value)
	case key == shellKey && configs.ValidShellName(value):
		err = checkShell(ctx, value)
	}
	if err != nil {
		return fmt.Errorf("%w; nothing was written", err)
	}
	return nil
}

func configWriteExit(err error) int {
	_, isKey := errors.AsType[*configs.KeyError](err)
	_, isValue := errors.AsType[*configs.ValueError](err)
	_, isEdit := errors.AsType[*configs.EditError](err)
	_, isConfig := errors.AsType[*configs.UserConfigError](err)
	_, isEnvironment := errors.AsType[*configs.EnvironmentError](err)
	if isKey || isValue || isEdit || isConfig || isEnvironment {
		return agentdomain.ExitUsage
	}
	return agentdomain.ExitError
}

func loaded(exitCode *int, load configLoader) (configs.Config, error) {
	cfg, err := load()
	if err != nil {
		*exitCode = agentdomain.ExitUsage
	}
	return cfg, err
}

func showConfig(ctx context.Context, stdout io.Writer, exitCode *int, load configLoader) error {
	cfg, err := loaded(exitCode, load)
	if err != nil {
		return err
	}
	sanitizer := newSanitizer()
	var b strings.Builder
	fmt.Fprintf(&b, "config file: %s\n", sanitizer.Reveal(cfg.Paths.UserConfig()))
	if !cfg.User.Found {
		b.WriteString("There is no config file there, so these are the built-in defaults.\n")
	}
	b.WriteString("\n")
	for _, s := range cfg.Settings() {
		fmt.Fprintf(&b, "%s = %s\n", s.Key, settingText(s, sanitizer))
	}
	b.WriteString("\n")
	sources := newKeySources(cfg)
	if store, err := sources.selectStore(ctx, cfg); err == nil && keyInUse(ctx, store) == "" {
		fmt.Fprintf(&b, "API key: none stored for %s at this address\n", sources.label)
	} else if err == nil {
		fmt.Fprintf(&b, "API key: from %s (key source %s)\n", sanitizer.Reveal(store.Describe()), store.Source())
	} else {
		fmt.Fprintf(&b, "API key: none usable: %s\n", sanitizer.Sanitize(err.Error()))
	}
	_, err = io.WriteString(stdout, b.String())
	return err
}

func configPaths(stdout io.Writer, exitCode *int, locate configLocator) error {
	p, err := locate()
	if err != nil {
		*exitCode = agentdomain.ExitUsage
		return err
	}
	sanitizer := newSanitizer()
	lines := [][2]string{
		{"config file", p.UserConfig()},
		{"config folder", p.Config},
	}
	for _, name := range slices.Sorted(maps.Keys(providerWirings)) {
		lines = append(lines, [2]string{"key file (" + name + ")", filepath.Join(p.Config, providerWirings[name].keyFile)})
	}
	lines = append(lines,
		[2]string{"themes", p.Themes()},
		[2]string{"state folder", p.State},
		[2]string{"sessions", p.Sessions()},
		[2]string{"logs", p.Logs()},
	)
	width := 0
	for _, l := range lines {
		width = max(width, len(l[0])+len(":"))
	}
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "%-*s %s\n", width, l[0]+":", sanitizer.Reveal(l[1]))
	}
	_, err = io.WriteString(stdout, b.String())
	return err
}

func checkConfig(ctx context.Context, stdout io.Writer, exitCode *int, load configLoader) error {
	cfg, err := loaded(exitCode, load)
	if err != nil {
		return err
	}
	if _, err := themeAtStart(cfg); err != nil {
		*exitCode = agentdomain.ExitUsage
		return err
	}
	if err := checkShell(ctx, cfg.Shell); err != nil {
		*exitCode = agentdomain.ExitUsage
		return err
	}
	if err := checkModelSettings(cfg); err != nil {
		*exitCode = agentdomain.ExitUsage
		return err
	}
	extensions, err := loadExtensions(ctx, processExtensionLoader(), cfg, "", false)
	if err == nil {
		err = extensions.unavailable
	}
	if err != nil {
		*exitCode = agentdomain.ExitUsage
		return err
	}
	sanitizer := newSanitizer()
	var b strings.Builder
	path := sanitizer.Reveal(cfg.Paths.UserConfig())
	if cfg.User.Found {
		fmt.Fprintf(&b, "%s is valid.\n", path)
	} else {
		fmt.Fprintf(&b, "There is no config file at %s, so the built-in defaults are in use.\n", path)
	}
	if cfg.User.Found {
		w, err := configModeWarning(cfg.Paths.UserConfig())
		if err != nil {
			*exitCode = agentdomain.ExitError
			return err
		}
		if w != "" {
			fmt.Fprintf(&b, "warning: %s\n", sanitizer.Sanitize(w))
		}
	}
	for _, w := range slices.Concat(configs.Lint(cfg, contain.RepositoryTop, shellparse.UserHome), hookWarnings(cfg, "", cfg.ShellRunner == configs.RunnerContainer, nil), extensions.notices) {
		fmt.Fprintf(&b, "warning: %s\n", sanitizer.Sanitize(w))
	}
	if err := formatNotSet(cfg); err != nil {
		fmt.Fprintf(&b, "warning: %s\n", sanitizer.Sanitize(err.Error()))
	}
	for _, w := range modelWarnings(ctx, cfg) {
		fmt.Fprintf(&b, "warning: %s\n", sanitizer.Sanitize(w))
	}
	_, err = io.WriteString(stdout, b.String())
	return err
}

func configModeWarning(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("checking the mode of %s: %w", path, err)
	}
	perm := info.Mode().Perm()
	if perm&0o077 == 0 {
		return "", nil
	}
	return fmt.Sprintf("other users can read or change %s (mode %04o), and it can hold tokens in MCP server arguments and hooks; chmod 600 %s makes it private", path, perm, path), nil
}
