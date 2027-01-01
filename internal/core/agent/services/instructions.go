package services

import (
	"strings"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (rn *run) enterFolders(a permission.Action) (domain.InstructionsSent, error) {
	if rn.deps.Instructions == nil {
		return domain.InstructionsSent{}, nil
	}
	var fresh []string
	for _, folder := range domain.EnteredFolders(rn.cfg.SessionRoot, a) {
		if !rn.entered[folder] {
			rn.entered[folder] = true
			fresh = append(fresh, folder)
		}
	}
	if len(fresh) == 0 {
		return domain.InstructionsSent{}, nil
	}
	loaded := rn.deps.Instructions.Folders(rn.ctx, rn.cfg.SessionRoot, fresh, rn.cfg.InstructionsMaxBytes, rn.instructionBytes)
	rn.instructionBytes += loaded.Bytes
	for _, notice := range loaded.Notices {
		if err := rn.emit(domain.Event{Kind: domain.EventNotice, Text: notice}); err != nil {
			return domain.InstructionsSent{}, err
		}
	}
	sent := domain.InstructionsSent{Folders: fresh, Files: loaded.Files, Block: loaded.Block}
	rn.mu.Lock()
	rn.sentFolders = append(rn.sentFolders, sent)
	rn.mu.Unlock()
	return sent, nil
}

func (r *Runner) instructionsText() string {
	blocks := []string{r.cfg.Instructions.Block}
	for _, sent := range r.sentFolders {
		blocks = append(blocks, sent.Block)
	}
	var b strings.Builder
	for _, block := range blocks {
		if block == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(block)
	}
	return b.String()
}

func (r *Runner) InstructionFiles() []domain.InstructionFile {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.instructionFiles()
}

func (r *Runner) instructionFiles() []domain.InstructionFile {
	files := append([]domain.InstructionFile(nil), r.cfg.Instructions.Files...)
	for _, sent := range r.sentFolders {
		files = append(files, sent.Files...)
	}
	return files
}
