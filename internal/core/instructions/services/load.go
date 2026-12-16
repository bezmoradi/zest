package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
	"github.com/bezmoradi/zest/internal/core/instructions/ports"
)

type Loaded struct {
	Files   []domain.File
	Notices []string
}

func (l Loaded) Block() string {
	return domain.Block(l.Files)
}

func Load(ctx context.Context, src ports.InstructionSource, rules ports.FileRules, home, sessionRoot string) Loaded {
	var out Loaded
	project, err := src.ProjectRoot(ctx, sessionRoot)
	if err != nil {
		out.Notices = append(out.Notices, fmt.Sprintf("reading AGENTS.md only from the session root: %v", err))
		project = sessionRoot
	}
	chain, err := domain.Chain(project, sessionRoot)
	if err != nil {
		out.Notices = append(out.Notices, fmt.Sprintf("reading AGENTS.md only from the session root: %v", err))
		chain = []domain.Location{{Base: sessionRoot, Rel: domain.FileName}}
	}
	left := domain.MaxBytes
	if home != "" {
		chain = append([]domain.Location{domain.PersonalLocation(home)}, chain...)
	}
	for i, loc := range chain {
		path := loc.Path()
		c, err := src.Read(ctx, loc, left)
		if err == nil {
			err = refusal(rules, path, c.Real)
		}
		switch {
		case errors.Is(err, domain.ErrNotFound):
			continue
		case err != nil:
			out.Notices = append(out.Notices, fmt.Sprintf("skipped %s: %v", path, err))
			continue
		case c.Truncated && len(c.Data) == 0:
			out.Notices = append(out.Notices, fmt.Sprintf("skipped %s: AGENTS.md files are capped at %d KiB in total, and the cap was already reached", path, domain.MaxBytes/1024))
			continue
		case c.Truncated:
			out.Notices = append(out.Notices, fmt.Sprintf("AGENTS.md files are capped at %d KiB in total, so %s was cut at the cap", domain.MaxBytes/1024, path))
		}
		left -= len(c.Data)
		f := domain.NewFile(path, c)
		f.Personal = home != "" && i == 0
		if !f.Empty() {
			out.Files = append(out.Files, f)
		}
	}
	return out
}
