package jsonl

import (
	"errors"
	"fmt"
	"slices"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

type wireExtension struct {
	Entry      string `json:"entry"`
	SHA256     string `json:"sha256"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitzero"`
	Detail     string `json:"detail,omitzero"`
	Message    string `json:"message,omitzero"`
	DurationMS int64  `json:"duration_ms"`
	InBytes    int64  `json:"in_bytes,omitzero"`
	OutBytes   int64  `json:"out_bytes,omitzero"`
	Original   string `json:"original,omitzero"`
}

func encodeExtension(w *wireEntry, e domain.Entry) {
	x := e.Extension
	w.CallID = e.CallID
	w.Extension = &wireExtension{
		Entry: x.Entry, SHA256: x.SHA256, Kind: x.Kind, Status: x.Status, Reason: x.Reason, Detail: x.Detail,
		Message: x.Message, DurationMS: x.DurationMS, InBytes: x.InBytes, OutBytes: x.OutBytes, Original: x.Original,
	}
}

func decodeExtension(w wireEntry, e *domain.Entry) error {
	x := w.Extension
	if x == nil || x.Entry == "" || w.CallID == "" {
		return errors.New("an extension_run record without its extension or call")
	}
	if !slices.Contains(domain.ExtensionRunKinds, x.Kind) {
		return fmt.Errorf("an extension_run record with an unknown kind %q", x.Kind)
	}
	if !slices.Contains(domain.ExtensionRunStatuses, x.Status) {
		return fmt.Errorf("an extension_run record with an unknown status %q", x.Status)
	}
	if (x.Status == domain.ExtensionRunFailed) != (x.Reason != "") {
		return errors.New("an extension_run record whose reason doesn't match its status")
	}
	e.Extension = domain.ExtensionRecord{
		Entry: x.Entry, SHA256: x.SHA256, Kind: x.Kind, Status: x.Status, Reason: x.Reason, Detail: x.Detail,
		Message: x.Message, DurationMS: x.DurationMS, InBytes: x.InBytes, OutBytes: x.OutBytes, Original: x.Original,
	}
	return nil
}

type wireDoor struct {
	Entry         string     `json:"entry"`
	Kind          string     `json:"kind"`
	Door          string     `json:"door"`
	Error         string     `json:"error,omitzero"`
	Message       string     `json:"message,omitzero"`
	Argv          []string   `json:"argv,omitzero"`
	Cwd           string     `json:"cwd,omitzero"`
	Stdin         string     `json:"stdin,omitzero"`
	ExitCode      *int       `json:"exit_code,omitzero"`
	Decision      string     `json:"decision,omitzero"`
	Method        string     `json:"method,omitzero"`
	URL           string     `json:"url,omitzero"`
	Status        int        `json:"status,omitzero"`
	SentBytes     int64      `json:"sent_bytes,omitzero"`
	ReceivedBytes int64      `json:"received_bytes,omitzero"`
	Remote        string     `json:"remote,omitzero"`
	Path          string     `json:"path,omitzero"`
	Files         *wireFiles `json:"files,omitzero"`
	DurationMS    int64      `json:"duration_ms"`
	Text          string     `json:"text,omitzero"`
	Answer        *string    `json:"answer,omitzero"`
	wireNet
	wireModel
}

type wireModel struct {
	InputTokens  int64 `json:"input_tokens,omitzero"`
	OutputTokens int64 `json:"output_tokens,omitzero"`
	CostMicroUSD int64 `json:"cost_micro_usd,omitzero"`
	CostUnknown  bool  `json:"cost_unknown,omitzero"`
}

type wireNet struct {
	Op                string `json:"op,omitzero"`
	Protocol          string `json:"protocol,omitzero"`
	Host              string `json:"host,omitzero"`
	Port              int    `json:"port,omitzero"`
	Local             string `json:"local,omitzero"`
	TLSVersion        string `json:"tls_version,omitzero"`
	ServerName        string `json:"server_name,omitzero"`
	DatagramsSent     int    `json:"datagrams_sent,omitzero"`
	DatagramsReceived int    `json:"datagrams_received,omitzero"`
	Connections       int    `json:"connections,omitzero"`
	Ended             string `json:"ended,omitzero"`
}

type wireFiles struct {
	Read    []string `json:"read,omitzero"`
	Created []string `json:"created,omitzero"`
	Changed []string `json:"changed,omitzero"`
	Renamed []string `json:"renamed,omitzero"`
	Deleted []string `json:"deleted,omitzero"`
	More    int      `json:"more,omitzero"`
}

func encodeDoor(w *wireEntry, e domain.Entry) {
	d := e.Door
	w.CallID = e.CallID
	door := &wireDoor{
		Entry: d.Entry, Kind: d.Kind, Door: d.Door, Error: d.Error, Message: d.Message, Argv: d.Argv, Cwd: d.Dir, Stdin: d.Stdin, Decision: d.Decision,
		Method: d.Method, URL: d.URL, Status: d.Status, SentBytes: d.SentBytes, ReceivedBytes: d.ReceivedBytes, Remote: d.Remote, DurationMS: d.DurationMS,
		Path: d.Path, wireNet: wireNet(d.Net), wireModel: wireModel(d.Model), Text: d.User.Text,
	}
	if d.User.Op != "" {
		door.Op = d.User.Op
	}
	if d.User.Op == "ask" && d.Error == "" {
		answer := d.User.Answer
		door.Answer = &answer
	}
	if f := d.Files; f != nil {
		door.Files = &wireFiles{Read: f.Read, Created: f.Created, Changed: f.Changed, Renamed: f.Renamed, Deleted: f.Deleted, More: f.More}
	}
	if d.Ran {
		code := d.ExitCode
		door.ExitCode = &code
	}
	w.Door = door
}

func decodeDoor(w wireEntry, e *domain.Entry) error {
	d := w.Door
	if d == nil || d.Entry == "" || w.CallID == "" {
		return errors.New("an extension_io record without its extension or call")
	}
	if !slices.Contains(domain.ExtensionRunKinds, d.Kind) {
		return fmt.Errorf("an extension_io record with an unknown kind %q", d.Kind)
	}
	if !slices.Contains(domain.DoorRecordDoors, d.Door) {
		return fmt.Errorf("an extension_io record with an unknown door %q", d.Door)
	}
	if d.Error != "" && !slices.Contains(domain.DoorRecordErrors, d.Error) {
		return fmt.Errorf("an extension_io record with an unknown error %q", d.Error)
	}
	ops := domain.DoorNetOps
	if d.Door == "user" {
		ops = domain.DoorUserOps
	}
	if d.Op != "" && !slices.Contains(ops, d.Op) {
		return fmt.Errorf("an extension_io record with an unknown op %q", d.Op)
	}
	if d.Ended != "" && !slices.Contains(domain.DoorNetEnded, d.Ended) {
		return fmt.Errorf("an extension_io record with an unknown end %q", d.Ended)
	}
	e.Door = domain.DoorRecord{
		Entry: d.Entry, Kind: d.Kind, Door: d.Door, Error: d.Error, Message: d.Message, Argv: d.Argv, Dir: d.Cwd, Stdin: d.Stdin, Ran: d.ExitCode != nil,
		Decision: d.Decision, Method: d.Method, URL: d.URL, Status: d.Status, SentBytes: d.SentBytes, ReceivedBytes: d.ReceivedBytes,
		Remote: d.Remote, DurationMS: d.DurationMS, Path: d.Path, Net: domain.DoorNet(d.wireNet), Model: domain.DoorModel(d.wireModel),
	}
	if d.Door == "user" {
		e.Door.Net.Op, e.Door.User = "", domain.DoorUser{Op: d.Op, Text: d.Text}
		if d.Answer != nil {
			e.Door.User.Answer = *d.Answer
		}
	}
	if f := d.Files; f != nil {
		e.Door.Files = &domain.DoorFiles{Read: f.Read, Created: f.Created, Changed: f.Changed, Renamed: f.Renamed, Deleted: f.Deleted, More: f.More}
	}
	if d.ExitCode != nil {
		e.Door.ExitCode = *d.ExitCode
	}
	return nil
}
