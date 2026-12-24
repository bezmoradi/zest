package services

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
	"github.com/bezmoradi/zest/internal/core/instructions/ports"
)

type Loaded struct {
	Files   []domain.File
	Bytes   int
	Notices []string
}

func (l Loaded) Block() string {
	return domain.Block(l.Files)
}

func (l Loaded) FolderBlock() string {
	return domain.FolderBlock(l.Files)
}

func LoadFolders(ctx context.Context, src ports.InstructionSource, rules ports.FileRules, withLocal bool, sessionRoot string, folders []string, used int) Loaded {
	var out Loaded
	left := max(domain.MaxBytes-used, 0)
	for _, rel := range folders {
		folder := domain.Folder{Base: sessionRoot, Rel: rel}
		for _, names := range folder.Names(withLocal) {
			if f, ok := out.readFirst(ctx, src, rules, folder, names, &left); ok {
				f.Folder = rel
				out.Files = append(out.Files, f)
			}
		}
	}
	out.Bytes = max(domain.MaxBytes-used, 0) - left
	return out
}

func Load(ctx context.Context, src ports.InstructionSource, rules ports.FileRules, withLocal bool, home, sessionRoot string) Loaded {
	var out Loaded
	project, err := src.ProjectRoot(ctx, sessionRoot)
	if err != nil {
		out.Notices = append(out.Notices, fmt.Sprintf("reading instruction files only from the session root: %v", err))
		project = sessionRoot
	}
	chain, err := domain.Chain(project, sessionRoot)
	if err != nil {
		out.Notices = append(out.Notices, fmt.Sprintf("reading instruction files only from the session root: %v", err))
		chain = []domain.Folder{domain.SessionFolder(sessionRoot)}
	}
	if home != "" {
		chain = append([]domain.Folder{domain.PersonalFolder(home)}, chain...)
	}
	left := domain.MaxBytes
	for _, folder := range chain {
		for _, names := range folder.Names(withLocal) {
			f, ok := out.readFirst(ctx, src, rules, folder, names, &left)
			if ok {
				out.Files = append(out.Files, f)
			}
		}
	}
	out.Bytes = domain.MaxBytes - left
	return out
}

func (out *Loaded) readFirst(ctx context.Context, src ports.InstructionSource, rules ports.FileRules, folder domain.Folder, names []string, left *int) (domain.File, bool) {
	for _, name := range names {
		loc := folder.File(name)
		path := loc.Path()
		c, err := src.Read(ctx, loc, *left)
		if err == nil {
			err = refusal(rules, path, c.Real)
		}
		switch {
		case errors.Is(err, domain.ErrNotFound):
			continue
		case err != nil:
			out.Notices = append(out.Notices, fmt.Sprintf("skipped %s: %s", path, plainReason(err)))
			return domain.File{}, false
		case c.Truncated:
			out.Notices = append(out.Notices, fmt.Sprintf("skipped %s: instruction files are capped at %d KiB in total, and it would go past the cap", path, domain.MaxBytes/1024))
			return domain.File{}, false
		}
		*left -= len(c.Data)
		f := domain.NewFile(path, c)
		f.Personal = folder.Personal
		return f, !f.Empty()
	}
	return domain.File{}, false
}

func plainReason(err error) string {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return pathErr.Err.Error()
	}
	return err.Error()
}
