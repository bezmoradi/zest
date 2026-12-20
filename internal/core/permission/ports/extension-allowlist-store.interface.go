package ports

import "github.com/bezmoradi/zest/internal/core/permission/domain"

type ExtensionAllowlistStore interface {
	ExtensionTools() []domain.ExtensionAllowEntry
	AllowExtensionTool(entry domain.ExtensionAllowEntry) (domain.EffectKind, error)
	Path() string
}
