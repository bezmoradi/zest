package domain

type BuildTask struct {
	ID       string
	Task     string
	DoneWhen string
}

type Handoff struct {
	Tasks []BuildTask
}

func (h *Handoff) List() []BuildTask {
	if h == nil {
		return nil
	}
	return h.Tasks
}
