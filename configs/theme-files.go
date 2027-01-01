package configs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	themeSuffix     = ".json"
	themeFolderMode = 0o700
	themeFileMode   = 0o600
)

func (p Paths) OldThemes() string { return filepath.Join(p.Config, "themes-version-1") }

var ErrThemeThere = errors.New("there is already a theme of this name")

func AddTheme(ctx context.Context, paths Paths, name string, data []byte, replace bool) (err error) {
	if err := os.MkdirAll(paths.Themes(), themeFolderMode); err != nil {
		return err
	}
	unlock, err := lockFile(ctx, paths.OldThemes())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	target := paths.themeFile(name)
	switch _, err := os.Lstat(target); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case !replace:
		return ErrThemeThere
	}
	return writeAtomic(target, data, themeFileMode)
}

func RemoveTheme(paths Paths, name string) error {
	return os.Remove(paths.themeFile(name))
}

func (p Paths) themeFile(name string) string {
	return filepath.Join(p.Themes(), name+themeSuffix)
}

type themeRewrite func(name string) (old, fresh []byte, ok bool)

func RewriteThemes(ctx context.Context, paths Paths, rewrite themeRewrite) ([]string, error) {
	entries, err := os.ReadDir(paths.Themes())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rewritten []string
	var problems error
	for _, entry := range entries {
		name, isTheme := strings.CutSuffix(entry.Name(), themeSuffix)
		if !isTheme {
			continue
		}
		if _, _, ok := rewrite(name); !ok {
			continue
		}
		done, err := replaceTheme(ctx, paths, entry, name, rewrite)
		if err != nil {
			problems = errors.Join(problems, fmt.Errorf("theme %s: %w", name, err))
		}
		if done {
			rewritten = append(rewritten, name)
		}
	}
	return rewritten, problems
}

func replaceTheme(ctx context.Context, paths Paths, entry fs.DirEntry, name string, rewrite themeRewrite) (done bool, err error) {
	unlock, err := lockFile(ctx, paths.OldThemes())
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	old, fresh, ok := rewrite(name)
	if !ok {
		return false, nil
	}
	info, err := entry.Info()
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(paths.OldThemes(), themeFolderMode); err != nil {
		return false, err
	}
	if err := keepOldTheme(paths.OldThemes(), name, old, info.Mode().Perm()); err != nil {
		return false, err
	}
	if err := writeAtomic(filepath.Join(paths.Themes(), entry.Name()), fresh, info.Mode().Perm()); err != nil {
		return false, err
	}
	return true, nil
}

func keepOldTheme(folder, name string, old []byte, mode fs.FileMode) error {
	for number := 1; ; number++ {
		file := filepath.Join(folder, name+themeSuffix)
		if number > 1 {
			file = filepath.Join(folder, fmt.Sprintf("%s-%d%s", name, number, themeSuffix))
		}
		kept, err := os.ReadFile(file)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return writeAtomic(file, old, mode)
		case err != nil:
			return err
		case bytes.Equal(kept, old):
			return nil
		}
	}
}
