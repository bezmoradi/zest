package main

import (
	"context"
	"fmt"
	"os"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/shells/local"
	"github.com/bezmoradi/zest/internal/adapters/tools"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
)

type shell struct {
	runner executionports.ShellRunner
	info   execution.ShellInfo
}

func newShell(ctx context.Context, cfg configs.Config, root string, kills *killSwitch) (shell, error) {
	runner := local.New(local.Config{Executable: cfg.Shell, SessionRoot: root})
	kills.add(runner.KillActive)
	info, err := runner.Describe(ctx)
	if err != nil {
		return shell{}, fmt.Errorf("finding the shell: %w", err)
	}
	return shell{runner: runner, info: info}, nil
}

func newTools(cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer) (agentports.ToolRegistry, error) {
	return newEvalTools(cfg, root, sh, sanitizer, evalOff{})
}

func newEvalTools(cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer, off evalOff) (agentports.ToolRegistry, error) {
	registry := tools.NewRegistry()
	tool := bash.New(bash.Config{
		Runner:         sh.runner,
		Sanitizer:      sanitizer,
		SessionRoot:    root,
		Env:            execution.ChildEnv(os.Environ(), cfg.APIKeyEnv, configs.DefaultAPIKeyEnv),
		Timeout:        cfg.ShellTimeout,
		MaxOutputBytes: cfg.MaxOutputBytes,
		ShellVersion:   sh.info.Version,
	})
	if err := registry.Register(tool); err != nil {
		return nil, err
	}
	if !off.keeps(switchEdit) {
		return registry, nil
	}
	if err := registry.Register(newEditTool(root, sanitizer, cfg.Paths)); err != nil {
		return nil, err
	}
	return registry, nil
}
