package domain

import (
	"fmt"
	"slices"
	"time"
)

type ReviewRowKind int

const (
	ReviewerRow ReviewRowKind = iota + 1
	MergeRow
	AdjudicatorRow
)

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
	What    string
	Base    string
	Started time.Time
	Rows    []ReviewRow
	Outcome ReviewOutcome
	Summary string
	Report  string
	Path    string
}

func (p ReviewProgress) Clone() ReviewProgress {
	p.Rows = slices.Clone(p.Rows)
	return p
}

func (r ReviewRow) Finished() bool {
	return r.State != RowRunning
}

func (r ReviewRow) Elapsed(now time.Time) time.Duration {
	if r.Started.IsZero() {
		return 0
	}
	if r.Finished() {
		return r.Ended.Sub(r.Started)
	}
	return now.Sub(r.Started)
}

func (r ReviewRow) Result() string {
	switch r.State {
	case RowStopped:
		if r.Why != "" {
			return r.Why
		}
		return "stopped by you"
	case RowFailed:
		return "failed: " + r.Why
	case RowDone:
		switch r.Kind {
		case MergeRow:
			return "merged into " + countOf(r.Findings, "finding", "findings")
		case AdjudicatorRow:
			if r.Verdict == "" {
				return "not checked: its verdict couldn't be read"
			}
			return r.Verdict
		}
		result := countOf(r.Findings, "finding", "findings")
		switch {
		case r.Findings < 0:
			result = "findings not counted"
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

func (p ReviewProgress) Counts() (running, done int) {
	for _, r := range p.Rows {
		if r.Finished() {
			done++
		} else {
			running++
		}
	}
	return running, done
}

func ReviewStoppedSummary(why string, finished int) string {
	switch finished {
	case 0:
		return "review " + why + "; no reviewer had finished, so nothing was saved"
	case 1:
		return "review " + why + "; the 1 finished report is saved"
	}
	return fmt.Sprintf("review %s; the %d finished reports are saved", why, finished)
}
