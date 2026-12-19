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

func (r *Runner) setActiveRun(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.activeRun = id
	if id == "" {
		r.steers = nil
	}
}
