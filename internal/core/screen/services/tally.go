package services

import "github.com/bezmoradi/zest/internal/core/screen/domain"

const failuresToStop = 3

type tally struct {
	asked       int
	failed      int
	said        bool
	why         string
	networkUses int
}

func (t *tally) stopped() bool { return t.failed >= failuresToStop }

func (t *tally) ended(why string) (firstFailure bool) {
	if t.stopped() {
		return false
	}
	t.why = why
	if why == "" {
		t.failed = 0
		return false
	}
	t.failed++
	firstFailure = !t.said
	t.said = true
	return firstFailure
}

func (t *tally) runs(name string, kind domain.OtherKind) domain.OtherRuns {
	return domain.OtherRuns{Name: name, Kind: kind, Runs: t.asked, NetworkUses: t.networkUses, Stopped: t.stopped(), Why: t.why}
}
