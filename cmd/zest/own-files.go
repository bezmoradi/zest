package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/configs"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const zestHomeInsideFormat = "ZEST_HOME is %s, inside the session root, so Zest's key file, config and sessions are in the project, where git can commit them and commands can read them; set ZEST_HOME to a folder outside the project"

func zestHomeNotice(paths configs.Paths, root string) (string, bool) {
	if paths.Home == "" || !(ownFolders{root}).holds(paths.Home) {
		return "", false
	}
	return fmt.Sprintf(zestHomeInsideFormat, paths.Home), true
}

type ownFolders []string

func (o ownFolders) holds(path string) bool {
	if slices.ContainsFunc(o, func(dir string) bool { return withinFold(dir, path) }) {
		return true
	}
	var folders []os.FileInfo
	for _, dir := range o {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			folders = append(folders, info)
		}
	}
	for dir := filepath.Clean(path); ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(dir); err == nil && slices.ContainsFunc(folders, func(f os.FileInfo) bool { return os.SameFile(info, f) }) {
			return true
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
}

func withinFold(dir, path string) bool {
	rel, err := filepath.Rel(strings.ToLower(filepath.Clean(dir)), strings.ToLower(filepath.Clean(path)))
	return err == nil && (rel == "." || filepath.IsLocal(rel))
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
