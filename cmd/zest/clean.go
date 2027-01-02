package main

import "github.com/bezmoradi/zest/configs"

const (
	cleanUsage        = "no skills, agents, hooks, MCP servers or other additions"
	cleanNotice       = "`--clean`: skills, agents, hooks, MCP servers, command tools and extensions are off for this run"
	cleanScreenNotice = "`--clean`: skills, agents, hooks, MCP servers, command tools, [[ui.items]], extensions, your theme and your own keys are off for this run"
)

func cleanConfig(cfg configs.Config) configs.Config {
	cfg.User.Hooks = nil
	cfg.User.Tools = nil
	cfg.User.Items = nil
	cfg.MCPServers = nil
	cfg.User.Extensions = nil
	cfg.Theme = configs.DefaultTheme
	cfg.CommandsKey, cfg.Keys = "", ownKeys()
	return cfg
}
