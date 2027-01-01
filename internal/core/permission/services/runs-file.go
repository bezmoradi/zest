package services

import (
	"context"
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

func (p *Policy) namingWhatRunsIt(ctx context.Context, req domain.ApprovalRequest) string {
	if req.Action.Kind != domain.ActionEdit || p.cfg.Allowlist == nil || p.cfg.FolderNames == nil {
		return req.Reason
	}
	names, err := p.cfg.FolderNames(req.SessionRoot)
	if err != nil {
		return domain.AsksAlso(req.Reason, domain.RunsUnread(err))
	}
	edit := req.Action.Edit
	if edit.Create {
		names = append(names, createdIn(req.SessionRoot, edit.Path)...)
	}
	var runs []domain.Entry
	for _, entry := range append(p.cfg.Allowlist.Current().Entries, p.session.list()...) {
		if entry.RunsFile(edit, req.SessionRoot, names) && !(domain.Allowlist{Entries: runs}).Has(entry) && p.runsUnasked(ctx, entry, req.SessionRoot) {
			runs = append(runs, entry)
		}
	}
	return domain.AsksAlso(req.Reason, domain.RunFile(runs))
}

func createdIn(folder, path string) []string {
	name, found := strings.CutPrefix(path, strings.TrimSuffix(folder, "/")+"/")
	if !found || strings.Contains(name, "/") {
		return nil
	}
	return []string{name}
}

func (p *Policy) runsUnasked(ctx context.Context, entry domain.Entry, root string) bool {
	command := domain.ApprovalRequest{SessionRoot: root, Action: domain.Action{Kind: domain.ActionCommand, Command: strings.Join(entry.Words, " ")}}
	command.Shell = p.classify(ctx, command)
	if _, allowed := p.automatic(ctx, &command); !allowed {
		return false
	}
	if p.cfg.Denylist == nil {
		return true
	}
	_, denied := refusal(p.cfg.Denylist.Denylist(), command.Shell)
	return !denied
}
