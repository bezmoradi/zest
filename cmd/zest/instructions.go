package main

import (
	"context"
	"os"

	"github.com/bezmoradi/zest/internal/adapters/instructions/agentsmd"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

func projectInstructions(ctx context.Context, files *agentsmd.Kept, root string, rules instructionRules, limits instructions.Limits) agentdomain.Instructions {
	home, err := os.UserHomeDir()
	loaded := instructions.Load(ctx, files, rules, limits, home, root)
	if err != nil {
		loaded.Notices = append([]string{instructions.Notice("not reading your own ~/.agents/AGENTS.md: %v", err)}, loaded.Notices...)
	}
	return agentInstructions(loaded, instructions.Loaded.Block)
}

func folderInstructions(ctx context.Context, root string, folders []string, used int, rules instructionRules, limits instructions.Limits) agentdomain.Instructions {
	loaded := instructions.LoadFolders(ctx, agentsmd.New(), rules, limits, root, folders, used)
	return agentInstructions(loaded, instructions.Loaded.FolderBlock)
}

func agentInstructions(loaded instructions.Loaded, block func(instructions.Loaded) string) agentdomain.Instructions {
	out := agentdomain.Instructions{Bytes: loaded.Bytes, Notices: loaded.Notices}
	for i, f := range loaded.Files {
		out.Files = append(out.Files, agentdomain.InstructionFile{Path: f.Path, Bytes: f.Bytes})
		f.Path, f.Folder, f.Text = conversation.MarkTags(f.Path), conversation.MarkTags(f.Folder), conversation.MarkForeign(f.Text)
		loaded.Files[i] = f
	}
	out.Block = block(loaded)
	return out
}
