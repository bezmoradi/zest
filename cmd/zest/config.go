package main

import (
	"reflect"
	"slices"
	"sync"

	"github.com/bezmoradi/zest/configs"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

const allowlistOfferNotice = "/allowlist-defaults offers ls, pwd and git status --porcelain for your allowlist, so they run without asking; git also runs programs the repository's .git/config names. It shows them and asks before adding them."

type userConfig struct {
	writing sync.Mutex
	path    string
	mu      sync.Mutex
	allowLists
	deny permission.Denylist
	ask  permission.Asklist
}

var (
	_ permissionports.AllowlistStore          = (*userConfig)(nil)
	_ permissionports.MCPAllowlistStore       = (*userConfig)(nil)
	_ permissionports.ExtensionAllowlistStore = (*userConfig)(nil)
	_ permissionports.DenylistStore           = (*userConfig)(nil)
	_ permissionports.AsklistStore            = (*userConfig)(nil)
)

func newUserConfig(cfg configs.Config) *userConfig {
	return &userConfig{path: cfg.Paths.UserConfig(), allowLists: listsOf(cfg.User), deny: cfg.User.Denylist(), ask: cfg.User.Asklist()}
}

func (u *userConfig) ExtensionTools() []permission.ExtensionAllowEntry {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.extTools)
}

func (u *userConfig) AllowExtensionTool(entry permission.ExtensionAllowEntry) (permission.EffectKind, error) {
	u.writing.Lock()
	defer u.writing.Unlock()
	user, kind, err := configs.AddExtensionTool(u.path, entry)
	if err != nil {
		return 0, err
	}
	u.useLists(user)
	return kind, nil
}

func (u *userConfig) useLists(user configs.User) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.allowLists = listsOf(user)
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

func (u *userConfig) replaceAsklist(ask permission.Asklist) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if reflect.DeepEqual(u.ask, ask) {
		return false
	}
	u.ask = ask
	return true
}

func (u *userConfig) replaceDenylist(deny permission.Denylist) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if reflect.DeepEqual(u.deny, deny) {
		return false
	}
	u.deny = deny
	return true
}

func (u *userConfig) MCPTools() []permission.MCPAllowEntry {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.mcpTools)
}

func (u *userConfig) AllowMCPTool(entry permission.MCPAllowEntry) (permission.EffectKind, error) {
	u.writing.Lock()
	defer u.writing.Unlock()
	user, kind, err := configs.AddMCPTool(u.path, entry)
	if err != nil {
		return 0, err
	}
	u.useLists(user)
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
	user, added, err := configs.AddAllow(u.path, entries)
	if err != nil {
		return 0, err
	}
	u.useLists(user)
	return added, nil
}

const allowlistOfferStamp = "allowlist-offer-shown"

func takeAllowlistOffer(paths configs.Paths, allow permission.Allowlist) (string, bool, error) {
	if len(allow.MissingDefaults()) == 0 {
		return "", false, nil
	}
	first, err := firstTime(paths, allowlistOfferStamp)
	if err != nil || !first {
		return "", false, err
	}
	return allowlistOfferNotice, true, markShown(paths, allowlistOfferStamp)
}
