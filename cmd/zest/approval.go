package main

import (
	"github.com/bezmoradi/zest/internal/adapters/prompters/terminal"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	"github.com/bezmoradi/zest/internal/core/permission/services"
)

func newApprover(yes bool, sanitizer contracts.Sanitizer) permissionports.Approver {
	prompter := terminal.New(terminal.Config{Sanitizer: sanitizer})
	return services.NewPolicy(services.PolicyConfig{Yes: yes}, prompter)
}
