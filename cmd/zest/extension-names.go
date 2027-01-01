package main

import (
	"context"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

func namesOf(use configs.ExtensionUse) agentdomain.BroughtNames {
	return agentdomain.BroughtNames{Commands: use.Commands, Sign: use.Sign}
}

func withNames(use configs.ExtensionUse, d agentdomain.ExtensionDescription) configs.ExtensionUse {
	use.Commands, use.Sign = nil, ""
	if use.Command {
		for _, c := range d.Commands {
			use.Commands = append(use.Commands, c.Name)
		}
	}
	if use.Completion {
		use.Sign = d.Sign
	}
	return use
}

func describedCommands(use configs.ExtensionUse, d agentdomain.ExtensionDescription) []agentdomain.ExtensionCommand {
	var commands []agentdomain.ExtensionCommand
	for _, name := range use.Commands {
		command := agentdomain.ExtensionCommand{Name: name}
		if i := slices.IndexFunc(d.Commands, func(c agentdomain.ExtensionCommand) bool { return c.Name == name }); i >= 0 {
			command = d.Commands[i]
		}
		commands = append(commands, command)
	}
	return commands
}

func (c extensionCheck) takeNames(entry configs.Extension) error {
	names := namesOf(entry.Use)
	if problem := c.taken.Problem(tui.OwnName, names); problem != "" {
		return agentdomain.RefuseExtension(entry.Name, "%s", problem)
	}
	c.taken.Take(entry.Name, names)
	return nil
}

func (c extensionCheck) checkNames(ctx context.Context, entry configs.Extension, held []string) error {
	for _, other := range c.cfg.User.Extensions {
		if other.Name != entry.Name && other.Enabled {
			c.taken.Take(other.Name, namesOf(other.Use))
		}
	}
	if entry.Use.Command {
		if err := c.takeFoundNames(ctx, held); err != nil {
			return err
		}
	}
	return c.takeNames(entry)
}

func (c extensionCheck) takeFoundNames(ctx context.Context, held []string) error {
	root, err := sessionRoot()
	if err != nil {
		return err
	}
	take := func(name, owner string) {
		if !slices.Contains(held, name) {
			c.taken.TakeName(name, owner)
		}
	}
	for _, s := range findSkills(ctx, root, c.cfg, false).List {
		take(s.Name, agentdomain.NameOfSkill(s.Scope.String()))
	}
	for _, a := range findAgents(ctx, root, newInstructionRules(c.cfg.Paths)).List {
		take(a.Name, agentdomain.NameOfAgent(a.Scope.String()))
	}
	return nil
}

func commandsInConfig(cfg configs.Config) []agentdomain.ActiveExtension {
	var active []agentdomain.ActiveExtension
	for _, entry := range cfg.User.Extensions {
		if entry.Enabled {
			active = append(active, agentdomain.ActiveExtension{Name: entry.Name, Commands: describedCommands(entry.Use, agentdomain.ExtensionDescription{})})
		}
	}
	return active
}
