package services

func (r *Runner) Autopilot() bool {
	if r.parent != nil {
		return r.parent.Autopilot()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.autopilot
}

func (r *Runner) StoreAutopilot(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.autopilot = on
}

func (r *Runner) endActiveRun() {
	r.mu.Lock()
	r.activeRun, r.awaitsRun = "", false
	unheard := r.steers
	r.steers = nil
	r.mu.Unlock()
	if r.parent == nil {
		return
	}
	for _, text := range unheard {
		r.parent.queueSteer(text)
	}
}
