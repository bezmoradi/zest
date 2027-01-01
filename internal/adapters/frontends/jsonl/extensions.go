package jsonl

import (
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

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
	InBytes    int64  `json:"in_bytes,omitzero"`
	OutBytes   int64  `json:"out_bytes,omitzero"`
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
	ActionID      string       `json:"action_id"`
	Extension     string       `json:"extension"`
	Kind          string       `json:"kind"`
	Door          string       `json:"door"`
	Error         string       `json:"error,omitempty"`
	Message       string       `json:"message,omitempty"`
	Argv          []string     `json:"argv,omitempty"`
	Cwd           string       `json:"cwd,omitempty"`
	Stdin         string       `json:"stdin,omitempty"`
	ExitCode      *int         `json:"exit_code,omitempty"`
	Decision      string       `json:"decision,omitempty"`
	Method        string       `json:"method,omitempty"`
	URL           string       `json:"url,omitempty"`
	Status        int          `json:"status,omitzero"`
	SentBytes     int64        `json:"sent_bytes,omitzero"`
	ReceivedBytes int64        `json:"received_bytes,omitzero"`
	Remote        string       `json:"remote,omitempty"`
	Path          string       `json:"path,omitempty"`
	Files         *filesRecord `json:"files,omitempty"`
	DurationMS    int64        `json:"duration_ms"`
	netRecord
	Text         string   `json:"text,omitempty"`
	Answer       *string  `json:"answer,omitempty"`
	InputTokens  int64    `json:"input_tokens,omitzero"`
	OutputTokens int64    `json:"output_tokens,omitzero"`
	CostUSD      *float64 `json:"cost_usd,omitempty"`
	CostUnknown  bool     `json:"cost_unknown,omitzero"`
}

type netRecord struct {
	Op                string `json:"op,omitempty"`
	Protocol          string `json:"protocol,omitempty"`
	Host              string `json:"host,omitempty"`
	Port              int    `json:"port,omitzero"`
	Local             string `json:"local,omitempty"`
	TLSVersion        string `json:"tls_version,omitempty"`
	ServerName        string `json:"server_name,omitempty"`
	DatagramsSent     int    `json:"datagrams_sent,omitzero"`
	DatagramsReceived int    `json:"datagrams_received,omitzero"`
	Connections       int    `json:"connections,omitzero"`
	Ended             string `json:"ended,omitempty"`
}

type filesRecord struct {
	Read    []string `json:"read,omitempty"`
	Created []string `json:"created,omitempty"`
	Changed []string `json:"changed,omitempty"`
	Renamed []string `json:"renamed,omitempty"`
	Deleted []string `json:"deleted,omitempty"`
	More    int      `json:"more,omitzero"`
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
		Stdin:      s.exact(u.Stdin),
		Decision:   u.Decision,
		Method:     s.exact(u.Method),
		URL:        s.exact(u.URL),
		Status:     u.Status,
		SentBytes:  u.SentBytes,
		Remote:     s.exact(u.Remote),
		DurationMS: u.Duration.Milliseconds(),

		ReceivedBytes: u.ReceivedBytes,
		netRecord:     netRecord(u.Net),
	}
	rec.Host, rec.ServerName = s.exact(u.Net.Host), s.exact(u.Net.ServerName)
	if u.Door == permission.DoorModel {
		cost := usd(u.Model.CostMicroUSD)
		rec.InputTokens, rec.OutputTokens, rec.CostUSD, rec.CostUnknown = u.Model.InputTokens, u.Model.OutputTokens, &cost, u.Model.CostUnknown
	}
	if u.Door == permission.DoorUser {
		rec.Op, rec.Text = u.User.Op, s.exact(u.User.Text)
		if u.User.Op == domain.DoorUserAsk && u.Error == "" {
			answer := s.exact(u.User.Answer)
			rec.Answer = &answer
		}
	}
	for _, a := range u.Argv {
		rec.Argv = append(rec.Argv, s.exact(a))
	}
	rec.Path = s.exact(u.Path)
	if f := u.Files; f != nil {
		exact := func(paths []string) []string {
			var out []string
			for _, p := range paths {
				out = append(out, s.exact(p))
			}
			return out
		}
		rec.Files = &filesRecord{Read: exact(f.Read), Created: exact(f.Created), Changed: exact(f.Changed), Renamed: exact(f.Renamed), Deleted: exact(f.Deleted), More: f.More}
	}
	if u.Ran {
		code := u.ExitCode
		rec.ExitCode = &code
	}
	return s.write(rec)
}
