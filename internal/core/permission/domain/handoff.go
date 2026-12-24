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

type TaskStatus string

const (
	TaskDone    TaskStatus = "done"
	TaskNotDone TaskStatus = "not_done"
	TaskBlocked TaskStatus = "blocked"
)

type TaskReport struct {
	ID       string
	Status   TaskStatus
	Evidence string
}

type BuildReport struct {
	Tasks          []TaskReport
	Decisions      []string
	Found          []string
	OutsideChanges []string
}
