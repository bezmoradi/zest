package services

type Live struct {
	Model        string
	Autopilot    bool
	ReadOnly     bool
	Builder      bool
	Instructions string
}

func (r *Runner) Live() (Live, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy() {
		return Live{}, ErrBusy
	}
	return Live{
		Model:        r.cfg.Model,
		Autopilot:    r.autopilot,
		ReadOnly:     r.readOnly,
		Builder:      r.builderOn,
		Instructions: r.cfg.Instructions.Block,
	}, nil
}

func (r *Runner) TakeOver(before *Runner) {
	before.mu.Lock()
	defer before.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messageBudget, r.denials = before.messageBudget, before.denials
	r.lastEnd, r.lastResendable = before.lastEnd, before.lastResendable
	r.unsure, r.cut, r.cutTold = before.unsure, before.cut, before.cutTold
	r.undoable, r.undone, r.passed = before.undoable, before.undone, before.passed
	r.passedOver, r.unchanged, r.asBefore = before.passedOver, before.unchanged, before.asBefore
	r.waiting, r.backgroundErr = before.waiting, before.backgroundErr
	r.snapshotFailure, r.toldLeftOut = before.snapshotFailure, before.toldLeftOut
	r.asked = before.asked
	r.warm, r.stopWarm = before.warm, before.stopWarm
	r.lastActivity, r.resendNotes, r.notesNudged = before.lastActivity, before.resendNotes, before.notesNudged
	if r.cfg.Model == before.cfg.Model {
		r.priceNoticeShown, r.sizeNoticeShown, r.noLongerFits = before.priceNoticeShown, before.sizeNoticeShown, before.noLongerFits
	}
	r.journalStopped.Store(before.journalStopped.Load())
	before.successor = r
}

func (r *Runner) lockNewest() *Runner {
	r.mu.Lock()
	for r.successor != nil {
		next := r.successor
		next.mu.Lock()
		r.mu.Unlock()
		r = next
	}
	return r
}
