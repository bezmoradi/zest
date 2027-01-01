package services

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var errDiffOff = conversation.OwnErrorf(noSnapshots + " of your files and `/diff` can't show what changed")

func (r *Runner) LastDiff(ctx context.Context) (session.TaskDiff, error) {
	if r.deps.Snapshots == nil {
		return session.TaskDiff{}, errDiffOff
	}
	r.mu.Lock()
	tasks, undone := slices.Clone(r.undoable), r.undone
	r.mu.Unlock()
	for _, task := range slices.Backward(tasks) {
		d, err := r.diffOf(ctx, task)
		if err != nil {
			return session.TaskDiff{}, domain.HideKeysInError(notShown(task, err), r.cfg.HiddenKeys())
		}
		if len(d.Files)+len(d.NotCovered) > 0 {
			return d, nil
		}
	}
	return session.TaskDiff{}, &session.NothingToShowError{Ran: len(tasks) > 0, Undone: undone}
}

func notShown(task session.Undoable, err error) error {
	if slow, ok := errors.AsType[*session.TookTooLongError](err); ok {
		return conversation.OwnErrorf("reading what the task %s changed %s, so Zest stopped; run `/diff` again", task.Named(), slow.Took())
	}
	return fmt.Errorf("can't show what the last task that may have changed files, %s, changed: %w", task.Named(), err)
}

func (r *Runner) diffOf(ctx context.Context, task session.Undoable) (session.TaskDiff, error) {
	if reason := task.Missing(); reason != "" {
		return session.TaskDiff{}, errors.New(reason)
	}
	r.mu.Lock()
	d := session.TaskDiff{Task: task, StillRunning: len(r.waiting[task.ID]) > 0}
	r.mu.Unlock()
	var err error
	if len(task.Edited) > 0 {
		if d.NotCovered, err = r.deps.Snapshots.NotCovered(ctx, task); err != nil {
			return session.TaskDiff{}, err
		}
	}
	if !task.Changed() {
		return d, nil
	}
	if d.Files, err = r.deps.Snapshots.FileDiffs(ctx, task.Before, task.After); err != nil {
		return session.TaskDiff{}, err
	}
	for i, f := range d.Files {
		if permission.SecretName(filepath.Join(r.cfg.SessionRoot, f.Path)) {
			d.Files[i] = f.WithoutLines(session.LooksSecret)
			continue
		}
		d.Files[i].Lines = r.hideAsShown(f.Lines)
	}
	return d, nil
}
