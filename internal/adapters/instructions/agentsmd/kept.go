package agentsmd

import (
	"context"
	"sync"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
	"github.com/bezmoradi/zest/internal/core/instructions/ports"
)

type Kept struct {
	source   Source
	fileMost int

	mu       sync.Mutex
	projects map[string]string
	files    map[domain.Location]keptFile
}

type keptFile struct {
	content domain.Content
	err     error
}

var _ ports.InstructionSource = (*Kept)(nil)

func NewKept(fileMost int) *Kept {
	return &Kept{fileMost: fileMost, projects: map[string]string{}, files: map[domain.Location]keptFile{}}
}

func (k *Kept) ProjectRoot(ctx context.Context, sessionRoot string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if project, known := k.projects[sessionRoot]; known {
		return project, nil
	}
	project, err := k.source.ProjectRoot(ctx, sessionRoot)
	if err == nil {
		k.projects[sessionRoot] = project
	}
	return project, err
}

func (k *Kept) Read(ctx context.Context, loc domain.Location, limit int) (domain.Content, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	file, known := k.files[loc]
	if !known {
		file.content, file.err = k.source.Read(ctx, loc, k.fileMost)
		if file.content.Truncated {
			file.content.Data = nil
		}
		if ctx.Err() == nil {
			k.files[loc] = file
		}
	}
	content := file.content
	if len(content.Data) > limit {
		content.Data, content.Truncated = content.Data[:limit:limit], true
	}
	return content, file.err
}
