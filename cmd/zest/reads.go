package main

import (
	"fmt"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/tools/read"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

func newReadTool(cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer) (agentports.Tool, error) {
	wiring, ok := providerWirings[cfg.Provider]
	if !ok {
		return nil, fmt.Errorf("unknown provider %q", cfg.Provider)
	}
	return read.New(read.Config{
		Sanitizer:   sanitizer,
		SessionRoot: root,
		Guarded:     zestFolders(cfg.Paths),
		InsideOnly:  sh.isolated,
		Images:      wiring.images(),
	})
}
