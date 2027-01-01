package services

import (
	"context"
	"slices"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var _ permissionports.PolicyRecorder = (*Runner)(nil)

func (r *Runner) RecordPolicy(_ context.Context, change permission.PolicyChange) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.deps.Journal == nil {
		return nil
	}
	policy := session.Policy{
		Trigger:            string(change.Trigger),
		Allowlist:          allowEntries(change.Allowlist.Entries),
		Added:              session.AllowEntry{Words: slices.Clone(change.Added.Words), Prefix: change.Added.Prefix},
		MCPTools:           slices.Clone(change.MCPTools),
		AddedMCPTool:       change.AddedMCPTool,
		ExtensionTools:     slices.Clone(change.ExtensionTools),
		AddedExtensionTool: change.AddedExtensionTool,
		Autopilot:          change.Autopilot,
		AskKinds:           change.AskKinds.Names(),
	}
	if change.Trigger == permission.TriggerResume && r.lastPolicy != nil && r.lastPolicy.SameRules(policy) {
		return nil
	}
	if _, err := r.deps.Journal.Append(session.Entry{Type: session.RecordPolicyChanged, RunID: r.activeRun, Policy: policy}); err != nil {
		return r.unsaved(err)
	}
	r.lastPolicy = &policy
	return nil
}

func allowEntries(entries []permission.Entry) []session.AllowEntry {
	out := make([]session.AllowEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, session.AllowEntry{Words: slices.Clone(e.Words), Prefix: e.Prefix})
	}
	return out
}
