package domain

import (
	"cmp"
	"slices"
	"time"
)

const (
	DoingThinking = "thinking"
	DoingWriting  = "writing"
	DoingWaiting  = "waiting for the first adjudicator"
)

type ReviewRowKind int

const (
	ReviewerRow ReviewRowKind = iota + 1
	AdjudicatorRow
	AgentRow
)

func (k ReviewRowKind) Writes() string {
	if k == AgentRow {
		return "answer"
	}
	return "report"
}

type ReviewRowState int

const (
	RowRunning ReviewRowState = iota + 1
	RowDone
	RowStopped
	RowFailed
)

type ReviewRow struct {
	ID           int
	Kind         ReviewRowKind
	Name         string
	State        ReviewRowState
	Doing        string
	Asking       bool
	Waiting      RetryWait
	Started      time.Time
	Ended        time.Time
	CostMicroUSD int64
	Findings     int
	Verdict      string
	Why          string
}

type ReviewOutcome string

const (
	ReviewRunning  ReviewOutcome = ""
	ReviewFinished ReviewOutcome = "finished"
	ReviewStopped  ReviewOutcome = "stopped"
	ReviewFailed   ReviewOutcome = "failed"
	ReviewAtLimit  ReviewOutcome = "limit"
)

type ReviewProgress struct {
	Agent   string
	What    string
	Base    string
	Started time.Time
	Rows    []ReviewRow
	Outcome ReviewOutcome
	Summary string
	Partial bool
	Serious int
	Report  string
	Path    string
}

func (p ReviewProgress) Clone() ReviewProgress {
	p.Rows = slices.Clone(p.Rows)
	return p
}

func (p ReviewProgress) Steps(before ReviewProgress, now time.Time) []string {
	var steps []string
	for i, row := range p.Rows {
		var was ReviewRow
		if i < len(before.Rows) {
			was = before.Rows[i]
		}
		if step := row.step(was, now); step != "" {
			steps = append(steps, row.Name+": "+step)
		}
	}
	switch p.Outcome {
	case ReviewFinished:
		steps = append(steps, p.Summary)
	case ReviewStopped, ReviewAtLimit:
		steps = append(steps, p.SavedSummary())
	}
	return steps
}

func (p ReviewProgress) SavedSummary() string {
	if p.Path == "" {
		return p.Summary
	}
	return p.Summary + " to " + p.Path
}

func (r ReviewRow) step(was ReviewRow, now time.Time) string {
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

func (r ReviewRow) Finished() bool {
	return r.State != RowRunning
}

func (r ReviewRow) Elapsed(now time.Time) time.Duration {
	if r.Finished() {
		return r.Ended.Sub(r.Started)
	}
	return now.Sub(r.Started)
}

func (r ReviewRow) Shown(now time.Time) string {
	if !r.Finished() {
		if notice, waiting := r.Waiting.Notice(now); waiting {
			return notice
		}
	}
	return r.Result()
}

func (r ReviewRow) Result() string {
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

func ReviewStoppedSummary(why string, reported bool) string {
	if !reported {
		return "review " + why + "; the reviewer hadn't finished, so nothing was saved"
	}
	return "review " + why + "; what it had found is saved"
}
