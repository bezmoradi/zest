package ports

type MCPAllowlistStore interface {
	MCPTools() []string
	AllowMCPTool(tool string) (bool, error)
	Path() string
}
