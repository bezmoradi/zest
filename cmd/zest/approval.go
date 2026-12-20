package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/classifiers/shellparse"
	"github.com/bezmoradi/zest/internal/adapters/prompters/terminal"
	"github.com/bezmoradi/zest/internal/adapters/shells/gitconfig"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	"github.com/bezmoradi/zest/internal/core/permission/services"
)

func newApprover(sanitizer contracts.Sanitizer, store *userConfig, cfg configs.Config, home bool) *services.Policy {
	prompter := terminal.New(terminal.Config{Sanitizer: sanitizer})
	return services.NewPolicy(policyConfig(store, home, cfg), prompter)
}

func denyFirst(store *userConfig, inner permissionports.Approver) permissionports.Approver {
	return services.NewDenyGate(store, shellparse.New(), inner)
}

func policyConfig(store *userConfig, home bool, cfg configs.Config) services.PolicyConfig {
	return services.PolicyConfig{
		Allowlist:     store,
		MCPAllowlist:  store,
		Asklist:       store,
		Classifier:    shellparse.ForEnv(commandEnv(cfg)),
		GitConfig:     gitconfig.New(commandEnv(cfg), gitConfigGit),
		RootHoldsHome: home,
		Places:        places(cfg.Paths),
	}
}

func gitConfigGit(root string) (string, error) {
	path, trap, err := trustedGit(root)
	if trap != "" {
		return "", errors.New(trap + ", and Zest won't run a git the project can supply")
	}
	if err != nil {
		return "", fmt.Errorf("find git: %w", err)
	}
	return path, nil
}

func places(paths configs.Paths) permission.Places {
	own := zestFolders(paths)
	home, err := os.UserHomeDir()
	if err != nil {
		return permission.Places{Own: own}
	}
	return permission.Places{Home: home, Own: own}
}
