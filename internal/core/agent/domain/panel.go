package domain

import (
	"cmp"
	"slices"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	DoingThinking = "thinking"
	DoingWriting  = "writing"
	DoingWaiting  = "waiting for the first adjudicator"
)

type PanelRowKind int

const (
	ReviewerRow PanelRowKind = iota + 1
	AdjudicatorRow
	AgentRow
)

func (k PanelRowKind) Writes() string {
	if k == AgentRow {
		return "answer"
	}
	return "report"
}

type PanelRowState int

const (
	RowRunning PanelRowState = iota + 1
	RowDone
	RowStopped
	RowFailed
)

type PanelRow struct {
	ID       int
	Kind     PanelRowKind
	Name     string
	State    PanelRowState
	Doing    string
	Asking   bool
	Waiting  RetryWait
	Started  time.Time
	Ended    time.Time
	Cost     conversation.Spent
	Findings int
	Verdict  string
	Why      string
}

type PanelOutcome string

const (
	PanelRunning  PanelOutcome = ""
	PanelFinished PanelOutcome = "finished"
	PanelStopped  PanelOutcome = "stopped"
	PanelFailed   PanelOutcome = "failed"
	PanelAtLimit  PanelOutcome = "limit"
)

type PanelProgress struct {
	Agent   string
	Started time.Time
	Rows    []PanelRow
	Outcome PanelOutcome
	Summary string
	Report  string
	Review  ReviewProgress
}

type ReviewProgress struct {
	What    string
	Base    string
	Partial bool
	Serious int
	Path    string
}

func (p PanelProgress) Clone() PanelProgress {
	p.Rows = slices.Clone(p.Rows)
	return p
}

func (p PanelProgress) Steps(before PanelProgress, now time.Time) []string {
	var steps []string
	for i, row := range p.Rows {
		var was PanelRow
		if i < len(before.Rows) {
			was = before.Rows[i]
		}
		if step := row.step(was, now); step != "" {
			steps = append(steps, row.Name+": "+step)
		}
	}
	switch p.Outcome {
	case PanelFinished:
		steps = append(steps, p.Summary)
	case PanelStopped, PanelAtLimit:
		steps = append(steps, p.SavedSummary())
	}
	return steps
}

func (p PanelProgress) SavedSummary() string {
	if p.Review.Path == "" {
		return p.Summary
	}
	return p.Summary + " to " + p.Review.Path
}

func (r PanelRow) step(was PanelRow, now time.Time) string {
	if r.Finished() {
		if was.Finished() || r.Kind == AgentRow {
			return ""
		}
		return r.Result()
	}
	if notice, waiting := r.Waiting.Notice(now); waiting && r.Waiting != was.Waiting {
		return notice
	}
	if r.Asking {
		return ""
	}
	switch r.Doing {
	case was.Doing, DoingThinking, DoingWriting:
		return ""
	}
	return r.Doing
}

func (r PanelRow) Finished() bool {
	return r.State != RowRunning
}

func (r PanelRow) Elapsed(now time.Time) time.Duration {
	if r.Finished() {
		return r.Ended.Sub(r.Started)
	}
	return now.Sub(r.Started)
}

func (r PanelRow) Shown(now time.Time) string {
	if !r.Finished() {
		if notice, waiting := r.Waiting.Notice(now); waiting {
			return notice
		}
	}
	return r.Result()
}

func (r PanelRow) Result() string {
	switch r.State {
	case RowStopped:
		if r.Why != "" {
			return OneLine(r.Why)
		}
		return "stopped by you"
	case RowFailed:
		return "failed: " + OneLine(r.Why)
	case RowDone:
		if r.Kind == AgentRow {
			return cmp.Or(r.Why, "answered")
		}
		if r.Kind == AdjudicatorRow {
			if r.Verdict == "" {
				return "not checked: its verdict couldn't be read"
			}
			return r.Verdict
		}
		result := CountOf(r.Findings, "finding", "findings")
		switch {
		case r.Findings < 0:
			result = "no list of findings"
		case r.Findings == 0:
			result = "no findings"
		}
		if r.Why != "" {
			result += "; " + r.Why
		}
		return result
	}
	return r.Doing
}

type PanelEnd struct {
	RunEnd
	Refused string
	Denied  int
	Ran     []Unasked
	Review  ReviewResult
}

func (e PanelEnd) AsRun() RunEnd {
	if e.Refused != "" {
		return RunEnd{Reason: EndError, Message: e.Refused, Own: e.Own, ExitCode: ExitUsage}
	}
	end := e.RunEnd
	if short := e.Review.Shortfall; short.Reason != 0 {
		end.Reason, end.Limit, end.Message = short.Reason, short.Limit, short.Why
	}
	end.SeriousFindings, end.NoChannelDenials, end.Unasked = e.Review.Serious, e.Denied, e.Ran
	end.ExitCode = ExitCodeFor(end)
	return end
}

func ReviewStoppedSummary(why string, reported bool) string {
	if !reported {
		return "review " + why + "; the reviewer hadn't finished, so nothing was saved"
	}
	return "review " + why + "; what it had found is saved"
}
