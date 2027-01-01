package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/parts"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
)

const themeNoticesFolder = "theme-notices-shown"

func standardLook() tui.Standard {
	return tui.Standard{Items: parts.Items(), Conversation: parts.Conversation()}
}

func (t themeFiles) Unsaid(theme string, items []string) ([]string, error) {
	if err := os.MkdirAll(filepath.Join(t.paths.State, themeNoticesFolder), 0o700); err != nil {
		return items, err
	}
	var unsaid []string
	for _, item := range items {
		stamp := filepath.Join(themeNoticesFolder, theme+"."+url.PathEscape(item))
		first, err := firstTime(t.paths, stamp)
		if err != nil {
			return items, err
		}
		if !first {
			continue
		}
		unsaid = append(unsaid, item)
		if err := leaveStamp(t.paths, stamp); err != nil {
			return items, err
		}
	}
	return unsaid, nil
}

func (t themeFiles) rewriteOlder(ctx context.Context) []string {
	rewritten, err := configs.RewriteThemes(ctx, t.paths, func(name string) (old, fresh []byte, ok bool) {
		if tui.IsBuiltInTheme(name) || !configs.ValidThemeName(name) {
			return nil, nil, false
		}
		return tui.RewriteTheme(t.Folder(), name, standardLook())
	})
	var about []string
	switch len(rewritten) {
	case 0:
	case 1:
		about = append(about, fmt.Sprintf("Zest rewrote the theme %s in the new format; the old file is in %s", rewritten[0], t.paths.OldThemes()))
	default:
		about = append(about, fmt.Sprintf("Zest rewrote the themes %s in the new format; the old files are in %s", strings.Join(rewritten, ", "), t.paths.OldThemes()))
	}
	if err != nil {
		about = append(about, "Zest couldn't rewrite every theme in the new format: "+err.Error())
	}
	return about
}
