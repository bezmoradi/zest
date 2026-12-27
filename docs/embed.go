package docs

import "embed"

//go:embed README.md security.md guides/*.md reference/*.md
var Files embed.FS
