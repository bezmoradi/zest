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
