package main

import (
	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/classifiers/shellparse"
	"github.com/bezmoradi/zest/internal/adapters/prompters/terminal"
	"github.com/bezmoradi/zest/internal/adapters/shells/gitconfig"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	"github.com/bezmoradi/zest/internal/core/permission/services"
)

func newApprover(yes bool, sanitizer contracts.Sanitizer, cfg configs.Config, home bool) *services.Policy {
	prompter := terminal.New(terminal.Config{Sanitizer: sanitizer})
	return services.NewPolicy(policyConfig(yes, newUserConfig(cfg), home, cfg), prompter)
}

func policyConfig(yes bool, store permissionports.AllowlistStore, home bool, cfg configs.Config) services.PolicyConfig {
	return services.PolicyConfig{
		Yes:           yes,
		Allowlist:     store,
		Classifier:    shellparse.New(),
		GitConfig:     gitconfig.New(commandEnv(cfg)),
		RootHoldsHome: home,
	}
}
