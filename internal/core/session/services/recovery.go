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
	if len(resumed.Pending) == 0 && (len(resumed.Unfinished) == 0 || cfg.Snapshots == nil) {
		return report, nil
	}
	if cfg.Journal == nil || cfg.Inspector == nil {
		return domain.RecoveryReport{}, errors.New("recovery: journal or process inspector not configured")
	}
	all := append([]domain.Entry(nil), entries...)
	snapshots := domain.SnapshotsBeforeCalls(entries)
	now := snapshotNow{snapshots: cfg.Snapshots}
	for _, p := range resumed.Pending {
		rec, blocked, err := decide(ctx, cfg, p)
		if err != nil {
			return domain.RecoveryReport{}, err
		}
		entry := domain.RecoveryEntry(p, rec)
		if before, ok := snapshots[p.Call.ID]; ok && p.ParentCallID == "" && blocked == nil && rec.Result.Status == domain.ResultOutcomeUnknown {
			if entry, err = now.changedSince(ctx, before, entry); err != nil {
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
	ended, err := now.endTasks(ctx, cfg.Journal, resumed.Unfinished)
	if err != nil {
		return domain.RecoveryReport{}, err
	}
	all = append(all, ended...)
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
	running := &domain.RunningCall{CallID: p.Call.ID, ParentCallID: p.ParentCallID, Agent: p.Agent, Action: p.Action, Launch: p.Launch, Identity: identity}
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

type snapshotNow struct {
	snapshots ports.Snapshots
	taken     bool
	id        string
	err       error
}

func (n *snapshotNow) take(ctx context.Context) (string, error) {
	if !n.taken {
		n.taken = true
		n.id, n.err = n.snapshots.Take(ctx)
	}
	return n.id, n.err
}

func (n *snapshotNow) changedSince(ctx context.Context, before string, entry domain.Entry) (domain.Entry, error) {
	if n.snapshots == nil {
		return entry, nil
	}
	now, err := n.take(ctx)
	if err != nil {
		entry.Recovery.ChangedUnknown = err.Error()
		return entry, nil
	}
	changed, err := n.snapshots.Changed(ctx, before, now)
	if err != nil {
		return entry, fmt.Errorf("listing what call %s changed: %w", entry.CallID, err)
	}
	entry.Snapshot, entry.Recovery.Changed = now, domain.ChangedPaths(changed)
	return entry, nil
}

func (n *snapshotNow) endTasks(ctx context.Context, journal ports.Journal, unfinished []string) ([]domain.Entry, error) {
	if n.snapshots == nil || len(unfinished) == 0 {
		return nil, nil
	}
	now, err := n.take(ctx)
	failure := ""
	if err != nil {
		now, failure = "", err.Error()
	}
	var ended []domain.Entry
	for _, runID := range unfinished {
		e := domain.Entry{Type: domain.RecordSnapshotAfter, RunID: runID, Snapshot: now, Text: failure}
		if err := journal.AppendSync(e); err != nil {
			return nil, fmt.Errorf("recording the snapshot after the task Zest stopped in: %w", err)
		}
		ended = append(ended, e)
	}
	return ended, nil
}
