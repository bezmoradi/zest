package main

import (
	"slices"
	"sync"

	"github.com/bezmoradi/zest/configs"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

const allowlistOfferNotice = "Zest can run ls, pwd and git status --porcelain without asking; git also runs programs the repository's .git/config names. /allowlist-defaults shows them and asks before adding them."

type userConfig struct {
	path     string
	mu       sync.Mutex
	list     permission.Allowlist
	mcpTools []permission.MCPAllowEntry
}

var (
	_ permissionports.AllowlistStore    = (*userConfig)(nil)
	_ permissionports.MCPAllowlistStore = (*userConfig)(nil)
)

func newUserConfig(cfg configs.Config) *userConfig {
	return &userConfig{path: cfg.Paths.UserConfig(), list: cfg.User.Allowlist(), mcpTools: slices.Clone(cfg.User.AllowMCPTools)}
}

func (u *userConfig) MCPTools() []permission.MCPAllowEntry {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.mcpTools)
}

func (u *userConfig) AllowMCPTool(entry permission.MCPAllowEntry) (permission.EffectKind, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	user, kind, err := configs.AddMCPTool(u.path, entry)
	if err != nil {
		return 0, err
	}
	u.list, u.mcpTools = user.Allowlist(), slices.Clone(user.AllowMCPTools)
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
	u.mu.Lock()
	defer u.mu.Unlock()
	user, added, err := configs.AddAllow(u.path, entries)
	if err != nil {
		return 0, err
	}
	u.list, u.mcpTools = user.Allowlist(), slices.Clone(user.AllowMCPTools)
	return added, nil
}

func takeAllowlistOffer(paths configs.Paths) (string, bool) {
	if first, recorded := firstTime(paths, "allowlist-offer-shown"); !first || !recorded {
		return "", false
	}
	return allowlistOfferNotice, true
}
