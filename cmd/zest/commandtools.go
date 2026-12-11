package main

import (
	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

func addCommandTools(registry agentports.ToolRegistry, cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer) error {
	for _, t := range cfg.User.Tools {
		spec := bash.CommandSpec{Name: t.Name, Description: t.Description}
		for _, a := range t.Command {
			spec.Args = append(spec.Args, bash.CommandArg{Text: a.Text, Input: a.Input})
		}
		for _, in := range t.Inputs {
			spec.Inputs = append(spec.Inputs, bash.CommandInput{Name: in.Name, Description: in.Description})
		}
		tool, err := bash.NewCommand(bashConfig(cfg, root, sh, sanitizer), spec)
		if err != nil {
			return err
		}
		if err := registry.Register(tool); err != nil {
			return err
		}
	}
	return nil
}
