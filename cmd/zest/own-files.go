package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	zestHomeInsideFormat     = "ZEST_HOME is %s, inside the session root %s, so Zest's whole config, the allowlist, autopilot and hooks included, would come from the project's files, and its key file and sessions would sit where git can commit them and commands can read them; set ZEST_HOME to a folder outside the project"
	configFolderInsideFormat = "%s puts Zest's config folder at %s, inside the session root %s, so Zest's whole config, the allowlist, autopilot and hooks included, would come from the project's files, and its key file would sit where git can commit it and commands can read it; set %s to a folder outside the project"
	stateFolderInsideFormat  = "%s puts Zest's state folder at %s, inside the session root %s, so its sessions, saved outputs and logs would sit where git can commit them and commands can read and change them; set %s to a folder outside the project"
)

func ownFoldersRefused(paths configs.Paths, root string, sanitizer contracts.Sanitizer) error {
	inside := func(folder string) bool { return folder != "" && (ownFolders{root}).holds(folder) }
	shown := func(folder string) string { return sanitizer.Reveal(asSetAndReal(folder)) }
	shownRoot := sanitizer.Reveal(root)
	switch {
	case paths.Home != "":
		if inside(paths.Home) {
			return usageError{fmt.Sprintf(zestHomeInsideFormat, shown(paths.Home), shownRoot)}
		}
	case paths.ConfigVariable != "" && inside(paths.Config):
		return usageError{fmt.Sprintf(configFolderInsideFormat, paths.ConfigVariable, shown(paths.Config), shownRoot, paths.ConfigVariable)}
	case paths.StateVariable != "" && inside(paths.State):
		return usageError{fmt.Sprintf(stateFolderInsideFormat, paths.StateVariable, shown(paths.State), shownRoot, paths.StateVariable)}
	}
	return nil
}

func asSetAndReal(folder string) string {
	if real, ok := contain.RealPath(folder); ok && real != filepath.Clean(folder) {
		return folder + " (which is " + real + ")"
	}
	return folder
}

type ownFolders []string

func (o ownFolders) holds(path string) bool {
	if slices.ContainsFunc(o, func(dir string) bool { return contain.WithinFold(dir, path) }) {
		return true
	}
	var folders []os.FileInfo
	for _, dir := range o {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			folders = append(folders, info)
		}
	}
	spellings := []string{filepath.Clean(path)}
	if real, ok := contain.RealPath(path); ok {
		spellings = append(spellings, real)
	}
	return slices.ContainsFunc(folders, func(f os.FileInfo) bool {
		return slices.ContainsFunc(spellings, func(p string) bool { return contain.UnderByIdentity(p, f) })
	})
}

type instructionRules struct {
	own ownFolders
}

func newInstructionRules(paths configs.Paths) instructionRules {
	return instructionRules{own: zestFolders(paths)}
}

func (instructionRules) SecretName(path string) bool {
	return permission.SecretName(path)
}

func (r instructionRules) ZestFolder(path string) bool {
	return r.own.holds(path)
}
