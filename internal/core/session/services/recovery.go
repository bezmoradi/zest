package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

const (
	waitEvery        = 250 * time.Millisecond
	decidedByUser    = "user"
	waitedDetail     = "It ended while Zest waited for it after the crash, but its output wasn't captured."
	terminatedDetail = "After the crash the user had Zest stop it, so it may have stopped partway."
	carriedOnDetail  = "After the crash the user chose to carry on without waiting, so it may still be running."
)

const editReadLimit = 64 << 20

type RecoveryConfig struct {
	Journal   ports.Journal
	Inspector executionports.ProcessInspector
	Files     executionports.FileEditor
	Chooser   ports.RecoveryChooser
	Snapshots ports.Snapshots
}

func Recover(ctx context.Context, cfg RecoveryConfig, entries []domain.Entry) (domain.RecoveryReport, error) {
	resumed, err := domain.Rebuild(entries)
	if err != nil {
		return domain.RecoveryReport{}, err
	}
	report := domain.RecoveryReport{Resumed: resumed}
	if len(resumed.Pending) == 0 {
		return report, nil
	}
	if cfg.Journal == nil || cfg.Inspector == nil {
		return domain.RecoveryReport{}, errors.New("recovery: journal or process inspector not configured")
	}
	all := append([]domain.Entry(nil), entries...)
	snapshotsBefore := domain.BeforeSnapshots(entries)
	for _, p := range resumed.Pending {
		rec, blocked, err := decide(ctx, cfg, p)
		if err != nil {
			return domain.RecoveryReport{}, err
		}
		entry := domain.RecoveryEntry(p, rec)
		if before := snapshotsBefore[p.Call.ID]; before != "" && p.ParentCallID == "" && blocked == nil && rec.Result.Status == domain.ResultOutcomeUnknown {
			if entry, err = changedSince(ctx, cfg.Snapshots, before, entry); err != nil {
				return domain.RecoveryReport{}, err
			}
		}
		if blocked != nil {
			if !domain.SamePending(p.Last, entry.Recovery) {
				if err := cfg.Journal.AppendSync(entry); err != nil {
					return domain.RecoveryReport{}, fmt.Errorf("recording the recovery of call %s: %w", p.Call.ID, err)
				}
				report.Recovered = append(report.Recovered, entry)
			}
			report.Blocked = blocked
			return report, nil
		}
		if err := cfg.Journal.AppendSync(entry); err != nil {
			return domain.RecoveryReport{}, fmt.Errorf("recording the recovery of call %s: %w", p.Call.ID, err)
		}
		report.Recovered = append(report.Recovered, entry)
		all = append(all, entry)
	}
	resumed, err = domain.Rebuild(all)
	if err != nil {
		return domain.RecoveryReport{}, err
	}
	if len(resumed.Pending) > 0 {
		return domain.RecoveryReport{}, fmt.Errorf("recovery left call %s without a result", resumed.Pending[0].Call.ID)
	}
	report.Resumed = resumed
	return report, nil
}

func decide(ctx context.Context, cfg RecoveryConfig, p domain.PendingCall) (domain.Recovery, *domain.RunningCall, error) {
	switch domain.Classify(p) {
	case domain.VerdictNeverRan:
		return domain.Recovery{Result: domain.NeverRanResult(p)}, nil, nil
	case domain.VerdictUnknown:
		return domain.Recovery{Result: domain.OutcomeUnknownResult("")}, nil, nil
	case domain.VerdictCheckFile:
		result, err := checkEdit(cfg, p)
		return domain.Recovery{Result: result}, nil, err
	}
	launch := execution.Launch{CallID: p.Call.ID, PGID: p.Launch.PGID, StartTime: p.Launch.StartTime}
	if !execution.ValidLaunch(launch) {
		return domain.Recovery{}, nil, fmt.Errorf("%w: call %s has no valid process group recorded", domain.ErrDamaged, p.Call.ID)
	}
	state, err := cfg.Inspector.Inspect(ctx, launch)
	if err != nil {
		return domain.Recovery{}, nil, fmt.Errorf("checking the process group of call %s: %w", p.Call.ID, err)
	}
	identity := state.String()
	if state == execution.ProcessGone {
		return domain.Recovery{Identity: identity, Result: domain.OutcomeUnknownResult("")}, nil, nil
	}
	running := &domain.RunningCall{CallID: p.Call.ID, ParentCallID: p.ParentCallID, Action: p.Action, Launch: p.Launch, Identity: identity}
	if cfg.Chooser == nil {
		return domain.Recovery{Pending: true, Identity: identity}, running, nil
	}
	choice, err := cfg.Chooser.Choose(ctx, *running)
	if err != nil {
		return domain.Recovery{}, nil, fmt.Errorf("asking what to do with call %s: %w", p.Call.ID, err)
	}
	rec := domain.Recovery{Identity: identity, DecidedBy: decidedByUser, Choice: choice}
	switch choice {
	case domain.ChoiceWait:
		if err := waitGone(ctx, cfg, launch); err != nil {
			return domain.Recovery{}, nil, err
		}
		rec.Result = domain.OutcomeUnknownResult(waitedDetail)
	case domain.ChoiceTerminate:
		if err := cfg.Inspector.Terminate(ctx, launch); err != nil {
			return domain.Recovery{}, nil, fmt.Errorf("stopping the process group of call %s: %w", p.Call.ID, err)
		}
		rec.Result = domain.OutcomeUnknownResult(terminatedDetail)
	case domain.ChoiceCarryOn:
		rec.Result = domain.OutcomeUnknownResult(carriedOnDetail)
	default:
		return domain.Recovery{}, nil, fmt.Errorf("unknown recovery choice %q for call %s", choice, p.Call.ID)
	}
	return rec, nil, nil
}

func checkEdit(cfg RecoveryConfig, p domain.PendingCall) (domain.Result, error) {
	if cfg.Files == nil {
		return domain.EditResult(p, false, "", errors.New("no file editor configured")), nil
	}
	if p.HasAction && p.Action.Path != "" {
		if err := cfg.Files.RemoveLeftover(p.Action.Path, execution.TempTag(p.Call.ID)); err != nil {
			return domain.Result{}, fmt.Errorf("recovering the edit of call %s: %w", p.Call.ID, err)
		}
	}
	state, err := cfg.Files.Read(execution.FileLocation{Path: p.Action.Path}, editReadLimit)
	switch {
	case err != nil:
		return domain.EditResult(p, false, "", err), nil
	case state.Kind == execution.FileMissing:
		return domain.EditResult(p, false, "", nil), nil
	case state.Kind == execution.FileRegular && !state.TooLarge:
		return domain.EditResult(p, true, state.SHA256, nil), nil
	}
	return domain.EditResult(p, true, "", nil), nil
}

func waitGone(ctx context.Context, cfg RecoveryConfig, launch execution.Launch) error {
	ticker := time.NewTicker(waitEvery)
	defer ticker.Stop()
	for {
		state, err := cfg.Inspector.Inspect(ctx, launch)
		if err != nil {
			return fmt.Errorf("checking process group %d: %w", launch.PGID, err)
		}
		if state == execution.ProcessGone {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func changedSince(ctx context.Context, snapshots ports.Snapshots, before string, entry domain.Entry) (domain.Entry, error) {
	if snapshots == nil {
		return entry, nil
	}
	now, err := snapshots.Take(ctx)
	if err != nil {
		entry.Recovery.ChangedUnknown = err.Error()
		return entry, nil
	}
	changed, err := snapshots.Changed(ctx, before, now)
	if err != nil {
		return entry, fmt.Errorf("listing what call %s changed: %w", entry.CallID, err)
	}
	entry.Snapshot = now
	entry.Recovery.Changed = changed
	return entry, nil
}
