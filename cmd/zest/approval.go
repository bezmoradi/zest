package main

import (
	"os"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/classifiers/shellparse"
	"github.com/bezmoradi/zest/internal/adapters/prompters/terminal"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	"github.com/bezmoradi/zest/internal/core/permission/services"
)

func newApprover(yes bool, sanitizer contracts.Sanitizer) permissionports.Approver {
	prompter := terminal.New(terminal.Config{Sanitizer: sanitizer})
	return services.NewPolicy(policyConfig(yes, loadedUserConfig()), prompter)
}

func loadedUserConfig() *userConfig {
	cfg, err := configs.Load(os.Getenv)
	if err != nil {
		return &userConfig{path: cfg.Paths.UserConfig(), list: permission.Allowlist{}}
	}
	return newUserConfig(cfg)
}

func policyConfig(yes bool, store permissionports.AllowlistStore) services.PolicyConfig {
	return services.PolicyConfig{Yes: yes, Allowlist: store, Classifier: shellparse.New()}
}
