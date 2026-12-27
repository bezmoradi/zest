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
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/keys/env"
	"github.com/bezmoradi/zest/internal/adapters/keys/file"
	"github.com/bezmoradi/zest/internal/adapters/keys/signin"
	"github.com/bezmoradi/zest/internal/adapters/providers/responses"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
)

type configLoader func() (configs.Config, error)

type configLocator func() (configs.Paths, error)

func configSources(path string) configs.Sources {
	return configs.Sources{
		Getenv:        os.Getenv,
		File:          path,
		Providers:     providerDecoders(),
		KeySources:    keySourceNames,
		OwnTools:      ownToolNames(),
		CheckShortcut: tui.CheckShortcut,
		Startable:     startableAfter,
	}
}

func configCommand(cfg configs.Config, verb string) string {
	return strings.TrimRight("zest config "+verb+" "+configFlag(cfg), " ")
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
		Long:  "Zest reads one config file: config.toml in its config folder, or the file\n--config names. It never reads config from the project.",
		Args:  subcommandArgs("zest config takes show, path, check, get, set, unset, add or remove"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "show",
		Short: "Print the effective config, defaults filled in, secrets left out",
		Args:  exactArgs(0, "zest config show takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return showConfig(cmd.Context(), stdout, exitCode, load)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "path",
		Short: "Print the config file and the folders Zest uses",
		Args:  exactArgs(0, "zest config path takes no arguments"),
		RunE: func(*cobra.Command, []string) error {
			return configPaths(stdout, exitCode, locate)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "check",
		Short: "Check the config file, risky allowlist entries and the model ID",
		Long:  "zest config check loads the config file, its theme and the extensions that are\non as starting Zest does, checks that shell.executable is bash and lies outside\nthe current folder and that explore.model is a model of the provider, warns\nabout risky allowlist entries, and checks model.id with\none request for the provider's model list and against the models of the other\nproviders.",
		Args:  exactArgs(0, "zest config check takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return checkConfig(cmd.Context(), stdout, exitCode, load)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set one key in the config file",
		Long:  "zest config set sets one key that zest config show lists and that holds one\nvalue, such as model.id or agent.max_run_cost_usd. The new value must pass the\nsame checks as loading, a new ui.theme must load as starting Zest loads it, a\nnew shell.executable must be bash and lie outside the current folder, and a new\nexplore.model or provider.name must leave explore.model a model of the\nprovider, or nothing is written. When another key is already wrong, a correct\nvalue is saved all the same, with a warning that names what is still wrong.\nIt also warns when model.id is a model of another provider.\nPut -- before a value that starts with -.",
		Args:  exactArgs(2, "zest config set takes a key and a value, such as zest config set model.id claude-sonnet-5-6"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return setConfig(cmd.Context(), stdout, stderr, exitCode, sources(), args[0], args[1])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "get <key>",
		Short: "Print the effective value of one key",
		Long:  "zest config get prints the value of one key that zest config set takes, after\ndefaults, the file and the environment, as zest config show prints it.",
		Args:  exactArgs(1, "zest config get takes a key, such as zest config get model.id"),
		RunE: func(_ *cobra.Command, args []string) error {
			return getConfig(stdout, exitCode, sources(), args[0])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "unset <key>",
		Short: "Remove one key from the config file, so its default applies",
		Long:  "zest config unset removes one key that zest config set takes from the config\nfile, keeping every other byte, so its default applies again. A key that isn't\nset leaves the file as it is. The new file must pass the same checks as\nloading, except that a key which was wrong before may stay wrong, with a warning\nthat names it, and without provider.name explore.model must be a model of the\ndefault provider, or nothing is written.",
		Args:  exactArgs(1, "zest config unset takes a key, such as zest config unset model.id"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return unsetConfig(cmd.Context(), stdout, stderr, exitCode, sources(), args[0])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "add <list-key> <entry>",
		Short: "Add one entry to a list in the config file",
		Long:  "zest config add adds one entry to a list key, keeping every other byte of the\nfile. permissions.allow, permissions.deny and permissions.ask take a command,\nsuch as 'npm test', or 'npm *' for every npm command. hooks, tools,\npermissions.allow_mcp_tools, permissions.allow_extension_tools and mcp.servers\ntake one TOML inline table, such as\n'{event = \"turn_end\", command = [\"make\", \"check\"]}'; an mcp.servers entry\nalso holds the server's name = \"…\". The new file must pass the same checks as\nloading, or nothing is written. telemetry.headers holds secrets: edit it by\nhand.",
		Args:  exactArgs(2, "zest config add takes a list key and an entry, such as zest config add permissions.allow 'npm test'"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return addConfig(cmd.Context(), stdout, stderr, exitCode, sources(), args[0], args[1])
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "remove <list-key> <entry|name|number>",
		Short: "Remove one entry from a list in the config file",
		Long:  "zest config remove removes one entry from a list key, keeping every other byte\nof the file. Name the entry as zest config add takes it for the permissions\nlists, by its name for tools, permissions.allow_mcp_tools,\npermissions.allow_extension_tools and mcp.servers, or by its number as zest\nconfig show lists it, counting from 1. The new file must pass the same checks\nas loading, or nothing is written.",
		Args:  exactArgs(2, "zest config remove takes a list key and an entry, such as zest config remove permissions.allow 'npm test' or zest config remove hooks 1"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return removeConfig(cmd.Context(), stdout, stderr, exitCode, sources(), args[0], args[1])
		},
	})
	return cmd
}

func addConfig(ctx context.Context, stdout, stderr io.Writer, exitCode *int, src configs.Sources, key, value string) error {
	sanitizer := newSanitizer()
	change, err := configs.AddListEntry(ctx, src, key, value)
	if err != nil {
		*exitCode = configWriteExit(err)
		return errors.New(sanitizer.Reveal(err.Error()))
	}
	if _, err := fmt.Fprintf(stdout, "Added %s to %s in %s.\n", sanitizer.Reveal(change.Entry), key, sanitizer.Reveal(change.Path)); err != nil {
		return err
	}
	if err := printWarnings(stderr, sanitizer, change.Warning); err != nil {
		return err
	}
	return printSavedWarnings(stderr, sanitizer, src, key)
}

func removeConfig(ctx context.Context, stdout, stderr io.Writer, exitCode *int, src configs.Sources, key, which string) error {
	sanitizer := newSanitizer()
	change, err := configs.RemoveListEntry(ctx, src, key, which)
	if err != nil {
		*exitCode = configWriteExit(err)
		return errors.New(sanitizer.Reveal(err.Error()))
	}
	if _, err := fmt.Fprintf(stdout, "Removed %s from %s in %s.\n", sanitizer.Reveal(change.Entry), key, sanitizer.Reveal(change.Path)); err != nil {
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
	return printWarnings(stderr, sanitizer, wrong, foreign)
}

func printWarnings(stderr io.Writer, sanitizer contracts.Sanitizer, warnings ...string) error {
	for _, text := range warnings {
		if text == "" {
			continue
		}
		if err := printNotice(stderr, "warning: "+sanitizer.Reveal(text)); err != nil {
			return err
		}
	}
	return nil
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
	if !sources.needed {
		fmt.Fprintf(&b, "API key: none, since %s needs none\n", sources.label)
	} else if store, err := sources.selectStore(ctx, cfg); err == nil {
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
		if wiring := providerWirings[name]; wiring.needsKey() {
			lines = append(lines, [2]string{"key file (" + name + ")", filepath.Join(p.Config, wiring.keyFile)})
		}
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
	for _, w := range slices.Concat(configs.Lint(cfg, shellparse.RepositoryTop, shellparse.UserHome), hookWarnings(cfg, "", cfg.ShellRunner == configs.RunnerContainer, nil), extensions.notices) {
		fmt.Fprintf(&b, "warning: %s\n", sanitizer.Sanitize(w))
	}
	if w := modelWarning(ctx, cfg); w != "" {
		fmt.Fprintf(&b, "warning: %s\n", sanitizer.Sanitize(w))
		if foreign := foreignModel(cfg); foreign != "" {
			fmt.Fprintf(&b, "warning: %s\n", sanitizer.Sanitize(foreign))
		}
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
