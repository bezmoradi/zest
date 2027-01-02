package main

import (
	"fmt"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/tools/askuser"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	"github.com/bezmoradi/zest/internal/adapters/tools/edit"
	"github.com/bezmoradi/zest/internal/adapters/tools/explore"
	"github.com/bezmoradi/zest/internal/adapters/tools/notes"
	"github.com/bezmoradi/zest/internal/adapters/tools/read"
	"github.com/bezmoradi/zest/internal/adapters/tools/skill"
	"github.com/bezmoradi/zest/internal/adapters/tools/toolbox"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

func ownToolNames() []string {
	return []string{
		bash.Name, edit.Name, read.Name, read.SearchName, skill.Name, toolbox.Name, explore.Name, askuser.Name,
		bash.ShellOutputName, bash.ShellStopName, bash.ShellWatchName, notes.Name, agentdomain.BuildTool, agentdomain.BuildDiffTool, agentdomain.BuildMessageTool, agentdomain.BuildReportTool,
	}
}

func checkOwnToolNames(registry agentports.ToolRegistry) error {
	own := ownToolNames()
	for _, spec := range registry.Specs() {
		tool, _ := registry.Lookup(spec.Name)
		_, command := tool.(*bash.Command)
		_, extension := tool.(*extensionTool)
		if !command && !extension && !slices.Contains(own, spec.Name) {
			return fmt.Errorf("the tool %q is missing from Zest's own tool names, so a command tool could take its name", spec.Name)
		}
	}
	return nil
}

func addCommandTools(registry agentports.ToolRegistry, cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer) error {
	for _, t := range cfg.User.Tools {
		spec := bash.CommandSpec{Name: t.Name, Description: t.Description}
		for _, a := range t.Command {
			spec.Args = append(spec.Args, bash.CommandArg{Text: a.Text, Input: a.Input})
		}
		for _, in := range t.Inputs {
			spec.Inputs = append(spec.Inputs, bash.CommandInput{Name: in.Name, Description: in.Description})
		}
		limits := bashConfig(cfg, root, sh, sanitizer)
		if t.Timeout > 0 {
			limits.Timeout, limits.TimeoutSetting = t.Timeout, configs.ToolTimeoutKey(t.Name)
		}
		tool, err := bash.NewCommand(limits, spec)
		if err != nil {
			return err
		}
		if err := registry.Register(tool); err != nil {
			return err
		}
	}
	return nil
}
