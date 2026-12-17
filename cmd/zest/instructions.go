package main

import (
	"context"
	"fmt"
	"os"

	"github.com/bezmoradi/zest/internal/adapters/instructions/agentsmd"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

func projectInstructions(ctx context.Context, root string, rules instructionRules) agentdomain.Instructions {
	home, err := os.UserHomeDir()
	loaded := instructions.Load(ctx, agentsmd.New(), rules, home, root)
	if err != nil {
		loaded.Notices = append([]string{fmt.Sprintf("not reading your own ~/.agents/AGENTS.md: %v", err)}, loaded.Notices...)
	}
	return agentInstructions(loaded, loaded.Block())
}

func folderInstructions(ctx context.Context, root string, folders []string, used int, rules instructionRules) agentdomain.Instructions {
	loaded := instructions.LoadFolders(ctx, agentsmd.New(), rules, root, folders, used)
	return agentInstructions(loaded, loaded.FolderBlock())
}

func agentInstructions(loaded instructions.Loaded, block string) agentdomain.Instructions {
	out := agentdomain.Instructions{Block: block, Bytes: loaded.Bytes, Notices: loaded.Notices}
	for _, f := range loaded.Files {
		out.Files = append(out.Files, agentdomain.InstructionFile{Path: f.Path, Bytes: f.Bytes})
	}
	return out
}
