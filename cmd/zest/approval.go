package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/classifiers/shellparse"
	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/prompters/terminal"
	"github.com/bezmoradi/zest/internal/adapters/shells/gitconfig"
	"github.com/bezmoradi/zest/internal/adapters/tools/read"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	"github.com/bezmoradi/zest/internal/core/permission/services"
)

func newApprover(prompter permissionports.Prompter, store *userConfig, config func() configs.Config, home bool) (*services.Policy, error) {
	return newPolicy(openPrompter{prompter}, store, config, home)
}

func newPolicy(prompter permissionports.Prompter, store *userConfig, config func() configs.Config, home bool) (*services.Policy, error) {
	program, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("find the zest that runs: %w", err)
	}
	return services.NewPolicy(policyConfig(store, home, config, program), fileCheckingPrompter{Prompter: prompter, src: configSources(config().Paths.File)}), nil
}

type fileCheckingPrompter struct {
	permissionports.Prompter
	src configs.Sources
}

func (p fileCheckingPrompter) Report(ctx context.Context, effect permission.Effect) error {
	if effect.Saved() {
		if warning := errors.Join(savedWarnings(p.src, "")); warning != nil {
			effect.Warning = warning.Error()
		}
	}
	return p.Prompter.Report(ctx, effect)
}

func newLinePrompter(sanitizer contracts.Sanitizer, stderr io.Writer) *terminal.Prompter {
	return terminal.New(terminal.Config{Sanitizer: sanitizer, Waiting: func() error {
		if isTerminal(stderr) {
			return nil
		}
		return printNotice(stderr, "waiting for your answer on the terminal")
	}})
}

type openPrompter struct {
	permissionports.Prompter
}

func (p openPrompter) Ask(ctx context.Context, req permission.ApprovalRequest) (permission.Answer, error) {
	promptOpen.Store(true)
	defer promptOpen.Store(false)
	return p.Prompter.Ask(ctx, req)
}

func denyFirst(store *userConfig, inner permissionports.Approver) permissionports.Approver {
	return services.NewDenyGate(store, shellparse.New(), inner)
}

func policyConfig(store *userConfig, home bool, config func() configs.Config, program string) services.PolicyConfig {
	cfg := config()
	guarded := places(cfg.Paths)
	guarded.Program = contain.Spellings(program)
	return services.PolicyConfig{
		Allowlist:          store,
		MCPAllowlist:       store,
		ExtensionAllowlist: store,
		Asklist:            store,
		Denylist:           store,
		AskKinds:           store,
		Classifier:         shellparse.ForEnv(commandEnv(cfg), ignoredFiles),
		GitConfig:          gitconfig.New(childEnv(config), gitConfigGit),
		RootHoldsHome:      home,
		Places:             guarded,
		FolderNames:        folderNames,
	}
}

func folderNames(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names, nil
}

func ignoredFiles(home, configHome string, roots []string) shellparse.IgnoredFiles {
	return read.NewIgnoredFiles(read.UserExcludes(home, configHome), roots)
}

func gitConfigGit(ctx context.Context, root string) (string, error) {
	path, trap, err := trustedGit(ctx, root)
	if trap != "" {
		return "", errors.New(trap + ", and Zest won't run a git the project can supply")
	}
	if err != nil {
		return "", fmt.Errorf("find git: %w", err)
	}
	return path, nil
}

func places(paths configs.Paths) permission.Places {
	return permission.Places{
		Home:      paths.UserHome,
		Own:       zestFolders(paths),
		Agents:    personalAgents(paths.UserHome),
		Originals: originalsFolders(paths),
		Config:    permission.ConfigFiles{Session: paths.UserConfig(), Commands: paths.CommandsConfig()},

		IsRepository: func(folder string) bool { return permission.IsGitFolder(folder, contain.Disk{}) },
		OwnsFolder:   contain.OwnsFolder,
		TooLong:      contain.TooLong,
		Respelled:    contain.Respelled,
	}
}

func originalsFolders(paths configs.Paths) []string {
	dir := paths.Originals()
	dirs := []string{dir}
	if real, ok := contain.RealPath(filepath.Dir(dir)); ok {
		if spelled := filepath.Join(real, filepath.Base(dir)); spelled != dir {
			dirs = append(dirs, spelled)
		}
	}
	return dirs
}
