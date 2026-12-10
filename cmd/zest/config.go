package main

import (
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/bezmoradi/zest/configs"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

const allowlistOfferNotice = "Zest can run ls, pwd and git status --porcelain without asking; git also runs programs the repository's .git/config names. /allowlist-defaults shows them and asks before adding them."

type userConfig struct {
	path string
	mu   sync.Mutex
	list permission.Allowlist
}

var _ permissionports.AllowlistStore = (*userConfig)(nil)

func newUserConfig(cfg configs.Config) *userConfig {
	return &userConfig{path: cfg.Paths.UserConfig(), list: cfg.User.Allowlist()}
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
	u.list = user.Allowlist()
	return added, nil
}

func takeAllowlistOffer(paths configs.Paths) (string, bool) {
	stamp := filepath.Join(paths.State, "allowlist-offer-shown")
	if _, err := os.Stat(stamp); err == nil || !errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	f, err := os.OpenFile(stamp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return "", false
	}
	_ = f.Close()
	return allowlistOfferNotice, true
}
