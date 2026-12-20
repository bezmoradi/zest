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
