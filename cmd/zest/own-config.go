package main

import (
	"slices"
	"sync"

	"github.com/bezmoradi/zest/configs"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

type ownConfig struct {
	file  string
	rules *ruleWatch
	setup *setupWatch

	mu   sync.Mutex
	user configs.User
}

func newOwnConfig(cfg configs.Config, rules *ruleWatch) *ownConfig {
	return &ownConfig{file: cfg.Paths.File, rules: rules, user: cfg.User}
}

func (o *ownConfig) known() configs.User {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.user
}

func (o *ownConfig) config() (configs.Config, error) {
	return configs.Settle(configSources(o.file), o.known())
}

func (o *ownConfig) reads(user configs.User) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.user = user
}

func (o *ownConfig) sources() configs.Sources {
	src := configSources(o.file)
	src.Writing, src.InUse = o.writing, o.known
	return src
}

func (o *ownConfig) writing(before, after configs.User) func(wrote bool) {
	savedRules := o.rules.writing(before, after)
	savedSetup := func(bool) {}
	if o.setup != nil {
		savedSetup = o.setup.writing(before, after)
	}
	return func(wrote bool) {
		if wrote {
			o.takes(before, after)
		}
		savedSetup(wrote)
		savedRules(wrote)
	}
}

func (o *ownConfig) takes(before, after configs.User) {
	o.mu.Lock()
	defer o.mu.Unlock()
	kinds := asks.Set(agentdomain.TakeOwnMembers(asks.All(), o.user.AskKinds(), before.AskKinds(), after.AskKinds()))
	o.user = takeOwnChange(o.user, before, after)
	if !slices.Equal(before.AskKinds(), after.AskKinds()) {
		o.user.AutopilotAsks = &kinds
	}
}

func (o *ownConfig) dropsModel() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.user.Model = ""
}

func (o *ownConfig) allows(entries []permission.Entry) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, entry := range entries {
		if list := o.user.Allowlist(); !list.Has(entry) {
			o.user.Allow = append(slices.Clone(o.user.Allow), entry)
		}
	}
}

func (o *ownConfig) allowsMCPTool(entry permission.MCPAllowEntry) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.user.AllowMCPTools = withTool(o.user.AllowMCPTools, entry, func(e permission.MCPAllowEntry) string { return e.Tool })
}

func (o *ownConfig) allowsExtensionTool(entry permission.ExtensionAllowEntry) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.user.AllowExtensionTools = withTool(o.user.AllowExtensionTools, entry, func(e permission.ExtensionAllowEntry) string { return e.Tool })
}

func withTool[E any](list []E, entry E, tool func(E) string) []E {
	list = slices.Clone(list)
	if at := slices.IndexFunc(list, func(e E) bool { return tool(e) == tool(entry) }); at >= 0 {
		list[at] = entry
		return list
	}
	return append(list, entry)
}

func (s *uiSessions) turnedByUser(server configs.MCPServer) bool {
	return slices.ContainsFunc(s.allowlist.own.known().MCPServers, func(known configs.MCPServer) bool {
		return known.Name == server.Name && known.Enabled == server.Enabled
	})
}
