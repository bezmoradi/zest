package ports

import "github.com/bezmoradi/zest/internal/core/permission/domain"

type MCPAllowlistStore interface {
	MCPTools() []domain.MCPAllowEntry
	AllowMCPTool(entry domain.MCPAllowEntry) (domain.EffectKind, error)
	Path() string
}
