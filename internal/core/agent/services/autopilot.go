package services

import "context"

func (r *Runner) Autopilot() bool {
	if r.autopilotOf != nil {
		return r.autopilotOf.Autopilot()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.autopilot
}

func (r *Runner) SetAutopilot(_ context.Context, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.autopilot = on
	return nil
}

func (r *Runner) setActiveRun(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.activeRun = id
}
