package services

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

var _ ports.OwnCommands = (*Runner)(nil)

func (r *Runner) RunOwnCommand(ctx context.Context, command domain.OwnCommand) (domain.Outcome, error) {
	id, err := r.claimForOwnCommand()
	if err != nil {
		return domain.Outcome{}, err
	}
	defer r.endActiveRun()
	out, err := r.deps.OwnShell.RunOwn(ctx, command.Command, domain.NoTimeLimit)
	keys := r.cfg.HiddenKeys()
	out = out.WithoutKeys(keys)
	if err != nil || command.Private {
		return out, err
	}
	ran := session.OwnCommand{Command: domain.HideKeys(command.Command, keys), Result: resultRecord(out)}
	if r.deps.Journal != nil {
		if _, err := r.deps.Journal.Append(session.Entry{Type: session.RecordUserCommand, RunID: id, OwnCommand: ran}); err != nil {
			return out, r.unsaved(err)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pendingCommands = append(r.pendingCommands, domain.RanCommand{Command: ran.Command, Result: ran.Result.Content})
	return out, nil
}

func ranCommands(saved []session.OwnCommand) []domain.RanCommand {
	ran := make([]domain.RanCommand, 0, len(saved))
	for _, c := range saved {
		ran = append(ran, domain.RanCommand{Command: c.Command, Result: c.Result.Content})
	}
	return ran
}

func (r *Runner) claimForOwnCommand() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy() {
		return "", ErrBusy
	}
	r.activeRun = newRunID()
	return r.activeRun, nil
}

func (r *Runner) ownCommandsNote() domain.OwnCommandsNote {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.waitingCommands()
}

func (r *Runner) waitingCommands() domain.OwnCommandsNote {
	return domain.NoteOwnCommands(r.pendingCommands, r.cfg.MaxCommandBytes)
}
