package main

import (
	"context"
	"slices"
	"sync"

	"github.com/bezmoradi/zest/configs"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

type userConfig struct {
	writing sync.Mutex
	own     *ownConfig
	path    string
	mu      sync.Mutex
	userRules
}

type userRules struct {
	allowLists
	deny permission.Denylist
	ask  permission.Asklist
	asks asks.Set
}

func rulesOf(user configs.User) userRules {
	return userRules{allowLists: listsOf(user), deny: user.Denylist(), ask: user.Asklist(), asks: user.AskKinds()}
}

var (
	_ permissionports.AllowlistStore          = (*userConfig)(nil)
	_ permissionports.MCPAllowlistStore       = (*userConfig)(nil)
	_ permissionports.ExtensionAllowlistStore = (*userConfig)(nil)
	_ permissionports.DenylistStore           = (*userConfig)(nil)
	_ permissionports.AsklistStore            = (*userConfig)(nil)
	_ permissionports.AskKindsStore           = (*userConfig)(nil)
)

func newUserConfig(cfg configs.Config, watch *ruleWatch) *userConfig {
	return &userConfig{own: newOwnConfig(cfg, watch), path: cfg.Paths.UserConfig(), userRules: rulesOf(cfg.User)}
}

func (u *userConfig) ExtensionTools() []permission.ExtensionAllowEntry {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.extTools)
}

func (u *userConfig) AllowExtensionTool(entry permission.ExtensionAllowEntry) (permission.EffectKind, error) {
	u.writing.Lock()
	defer u.writing.Unlock()
	kind, err := configs.AddExtensionTool(u.own.sources(), entry)
	if err != nil {
		return 0, err
	}
	u.own.allowsExtensionTool(entry)
	u.useLists()
	return kind, nil
}

func (u *userConfig) useLists() {
	lists := listsOf(u.own.known())
	u.mu.Lock()
	defer u.mu.Unlock()
	u.allowLists = lists
}

func (u *userConfig) Denylist() permission.Denylist {
	u.mu.Lock()
	defer u.mu.Unlock()
	return permission.Denylist{Entries: slices.Clone(u.deny.Entries)}
}

func (u *userConfig) Asklist() permission.Asklist {
	u.mu.Lock()
	defer u.mu.Unlock()
	return permission.Asklist{Entries: slices.Clone(u.ask.Entries)}
}

func (u *userConfig) rules() userRules {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.userRules
}

func (u *userConfig) named() permission.Rules {
	return u.rules().named()
}

func (u *userConfig) AskKinds() asks.Set {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.asks)
}

func (u *userConfig) StopAsking(ctx context.Context, kind asks.Kind) error {
	u.writing.Lock()
	defer u.writing.Unlock()
	if _, err := configs.SetAskKinds(ctx, u.own.sources(), kindSwitch(kind, false).to); err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.asks = u.asks.Without(kind)
	return nil
}

func (u *userConfig) noLimits() bool {
	rules := u.rules()
	return len(rules.asks)+len(rules.ask.Entries)+len(rules.deny.Entries) == 0
}

func (u *userConfig) replace(rules userRules) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.userRules = rules
}

func (u *userConfig) MCPTools() []permission.MCPAllowEntry {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.mcpTools)
}

func (u *userConfig) AllowMCPTool(entry permission.MCPAllowEntry) (permission.EffectKind, error) {
	u.writing.Lock()
	defer u.writing.Unlock()
	kind, err := configs.AddMCPTool(u.own.sources(), entry)
	if err != nil {
		return 0, err
	}
	u.own.allowsMCPTool(entry)
	u.useLists()
	return kind, nil
}

func (u *userConfig) Current() permission.Allowlist {
	u.mu.Lock()
	defer u.mu.Unlock()
	return permission.Allowlist{Entries: append([]permission.Entry(nil), u.list.Entries...)}
}

func (u *userConfig) Path() string {
	return u.path
}

func (u *userConfig) Add(entries []permission.Entry) (int, error) {
	u.writing.Lock()
	defer u.writing.Unlock()
	added, err := configs.AddAllow(u.own.sources(), entries)
	if err != nil {
		return 0, err
	}
	u.own.allows(entries)
	u.useLists()
	return added, nil
}
