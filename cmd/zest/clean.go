package main

import "github.com/bezmoradi/zest/configs"

const (
	cleanUsage  = "no skills, agents, hooks, MCP, command tools, extensions"
	cleanNotice = "--clean: skills, agents, hooks, MCP servers, command tools and extensions are off for this run"
)

func cleanConfig(cfg configs.Config) configs.Config {
	cfg.User.Hooks = nil
	cfg.User.Tools = nil
	cfg.MCPServers = nil
	cfg.User.Extensions = nil
	return cfg
}
