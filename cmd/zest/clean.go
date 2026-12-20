package main

import "github.com/bezmoradi/zest/configs"

const (
	cleanUsage  = "turn off skills, hooks, MCP servers and command tools"
	cleanNotice = "--clean: skills, hooks, MCP servers and command tools are off for this run"
)

func withoutExtensions(cfg configs.Config) configs.Config {
	cfg.User.Hooks = nil
	cfg.User.Tools = nil
	cfg.MCPServers = nil
	cfg.User.Extensions = nil
	return cfg
}
