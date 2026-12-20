package jsonl

import "github.com/bezmoradi/zest/internal/core/agent/domain"

type extensionRunRecord struct {
	header
	ActionID   string `json:"action_id"`
	Extension  string `json:"extension"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Message    string `json:"message,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	InBytes    int64  `json:"in_bytes,omitempty"`
	OutBytes   int64  `json:"out_bytes,omitempty"`
	Original   string `json:"original,omitempty"`
}

func (s *Sink) extensionRun(ev domain.Event) error {
	run := ev.Extension
	return s.write(extensionRunRecord{
		header:     s.head("extension_run", ev),
		ActionID:   s.exact(ev.CallID),
		Extension:  s.exact(run.Entry),
		Kind:       run.Kind,
		Status:     run.Status,
		Reason:     run.Reason,
		Detail:     s.clean(run.Detail),
		Message:    s.clean(run.Message),
		DurationMS: run.Duration.Milliseconds(),
		InBytes:    run.InBytes,
		OutBytes:   run.OutBytes,
		Original:   s.exact(run.Original),
	})
}

type extensionIORecord struct {
	header
	ActionID      string   `json:"action_id"`
	Extension     string   `json:"extension"`
	Kind          string   `json:"kind"`
	Door          string   `json:"door"`
	Error         string   `json:"error,omitempty"`
	Message       string   `json:"message,omitempty"`
	Argv          []string `json:"argv,omitempty"`
	Cwd           string   `json:"cwd,omitempty"`
	ExitCode      *int     `json:"exit_code,omitempty"`
	Decision      string   `json:"decision,omitempty"`
	Method        string   `json:"method,omitempty"`
	URL           string   `json:"url,omitempty"`
	Status        int      `json:"status,omitempty"`
	SentBytes     int64    `json:"sent_bytes,omitempty"`
	ReceivedBytes int64    `json:"received_bytes,omitempty"`
	Remote        string   `json:"remote,omitempty"`
	DurationMS    int64    `json:"duration_ms"`
}

func (s *Sink) extensionIO(ev domain.Event) error {
	u := ev.DoorUse
	rec := extensionIORecord{
		header:     s.head("extension_io", ev),
		ActionID:   s.exact(ev.CallID),
		Extension:  s.exact(u.Entry),
		Kind:       u.Kind,
		Door:       string(u.Door),
		Error:      u.Error,
		Message:    s.clean(u.Message),
		Cwd:        s.exact(u.Dir),
		Decision:   u.Decision,
		Method:     s.exact(u.Method),
		URL:        s.exact(u.URL),
		Status:     u.Status,
		SentBytes:  u.SentBytes,
		Remote:     s.exact(u.Remote),
		DurationMS: u.Duration.Milliseconds(),

		ReceivedBytes: u.ReceivedBytes,
	}
	for _, a := range u.Argv {
		rec.Argv = append(rec.Argv, s.exact(a))
	}
	if u.Ran {
		code := u.ExitCode
		rec.ExitCode = &code
	}
	return s.write(rec)
}
