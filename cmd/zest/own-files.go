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

const zestHomeInsideFormat = "ZEST_HOME is %s, inside the session root %s, so Zest's whole config, the allowlist, autopilot and hooks included, would come from the project's files, and its key file and sessions would sit where git can commit them and commands can read them; set ZEST_HOME to a folder outside the project"

func zestHomeRefused(paths configs.Paths, root string, sanitizer contracts.Sanitizer) error {
	if paths.Home == "" || !(ownFolders{root}).holds(paths.Home) {
		return nil
	}
	return usageError{fmt.Sprintf(zestHomeInsideFormat, sanitizer.Reveal(paths.Home), sanitizer.Reveal(root))}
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
	return slices.ContainsFunc(folders, func(f os.FileInfo) bool { return contain.UnderByIdentity(filepath.Clean(path), f) })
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
