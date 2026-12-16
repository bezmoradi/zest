package services

import (
	"slices"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
	"github.com/bezmoradi/zest/internal/core/instructions/ports"
)

func refusal(rules ports.FileRules, paths ...string) error {
	paths = slices.DeleteFunc(paths, func(p string) bool { return p == "" })
	if slices.ContainsFunc(paths, rules.SecretName) {
		return domain.ErrSecretName
	}
	if slices.ContainsFunc(paths, rules.ZestFolder) {
		return domain.ErrZestFolder
	}
	return nil
}
