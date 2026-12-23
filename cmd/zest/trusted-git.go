package main

import (
	"os/exec"

	"github.com/bezmoradi/zest/internal/adapters/classifiers/shellparse"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func trustedGit(root string) (path, trap string, err error) {
	if trap := shellparse.New().Classify(permission.NewEffort(nil), permission.Script{Text: "git"}, root).PathTrap; trap != "" {
		return "", trap, nil
	}
	path, err = exec.LookPath("git")
	return path, "", err
}
