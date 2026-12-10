package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/keys/env"
	"github.com/bezmoradi/zest/internal/adapters/keys/file"
	"github.com/bezmoradi/zest/internal/adapters/providers/anthropic"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

type configLoader func() (configs.Config, error)

type configLocator func() (configs.Paths, error)

func configSources(path string) configs.Sources {
	return configs.Sources{
		Getenv:     os.Getenv,
		File:       path,
		Providers:  map[string]configs.ProviderDecoder{anthropic.Name: decodeAnthropic},
		KeySources: keySourceNames(),
	}
}

func loadConfig(path string) (configs.Config, error) {
	return configs.Load(configSources(path))
}

func decodeAnthropic(table map[string]any) (configs.ProviderSettings, error) {
	s, err := anthropic.DecodeSettings(table)
	if err != nil {
		return configs.ProviderSettings{}, err
	}
	return configs.ProviderSettings{APIKeyEnv: s.APIKeyEnv, KeySource: s.KeySource, BaseURL: s.BaseURL, Effort: s.Effort}, nil
}

func keySourceNames() []string {
	return []string{file.New("").Source(), env.New("").Source()}
}

func newConfigCommand(stdout io.Writer, exitCode *int, load configLoader, locate configLocator) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Show, locate or check the config file",
		Long:  "Zest reads one config file: config.toml in its config folder, or the file --config names. It never reads config from the project.",
		Args:  noKeyArgs("zest config takes show, path or check"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "show",
		Short: "Print the effective config, with every default filled in and no secrets",
		Args:  noKeyArgs("zest config show takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return showConfig(cmd.Context(), stdout, exitCode, load)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "path",
		Short: "Print the config file and the folders Zest uses",
		Args:  noKeyArgs("zest config path takes no arguments"),
		RunE: func(*cobra.Command, []string) error {
			return configPaths(stdout, exitCode, locate)
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "check",
		Short: "Check the config file and warn about risky allowlist entries",
		Args:  noKeyArgs("zest config check takes no arguments"),
		RunE: func(*cobra.Command, []string) error {
			return checkConfig(stdout, exitCode, load)
		},
	})
	return cmd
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
		switch {
		case s.Value == "":
			fmt.Fprintf(&b, "%s = (%s)\n", s.Key, sanitizer.Reveal(s.Note))
		case s.Note == "":
			fmt.Fprintf(&b, "%s = %s\n", s.Key, sanitizer.Reveal(s.Value))
		default:
			fmt.Fprintf(&b, "%s = %s (%s)\n", s.Key, sanitizer.Reveal(s.Value), sanitizer.Reveal(s.Note))
		}
	}
	b.WriteString("\n")
	sources := newKeySources(cfg)
	if store, err := sources.selectStore(ctx, cfg); err == nil {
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
		{"key file", filepath.Join(p.Config, file.Name)},
		{"themes", p.Themes()},
		{"state folder", p.State},
		{"sessions", p.Sessions()},
		{"logs", p.Logs()},
	}
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "%s: %s\n", l[0], sanitizer.Reveal(l[1]))
	}
	_, err = io.WriteString(stdout, b.String())
	return err
}

func checkConfig(stdout io.Writer, exitCode *int, load configLoader) error {
	cfg, err := loaded(exitCode, load)
	if err != nil {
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
	for _, w := range configs.Lint(cfg) {
		fmt.Fprintf(&b, "warning: %s\n", sanitizer.Sanitize(w))
	}
	_, err = io.WriteString(stdout, b.String())
	return err
}
