package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const SchemaVersion = 8

const maxSessionIDLength = 128

type Header struct {
	SchemaVersion int
	SessionID     string
	Created       time.Time
	Root          string
	Model         string
	Provider      string
	ShellPath     string
	ShellVersion  string
	ShellRunner   string
	ZestVersion   string
	System        string
	Tools         []conversation.ToolSpec
	Web           conversation.WebSwitch
	ForkedFrom    string
	ForkedAtSeq   int64
}

func (h Header) Older() bool { return h.SchemaVersion < SchemaVersion }

func (h Header) CanContinue() error {
	if h.Older() {
		return conversation.OwnErrorf("was written by an older version of Zest (journal schema version %d; this Zest writes version %d), so it can't be continued; the file is unchanged. Run `zest` to start a new session", h.SchemaVersion, SchemaVersion)
	}
	return nil
}

func (e Entry) Follows(seq int64, id string) error {
	if e.Seq != seq+1 {
		return fmt.Errorf("sequence number %d follows %d, so a record is missing or out of order", e.Seq, seq)
	}
	if e.ParentID != id {
		return fmt.Errorf("parent_id %q doesn't name the previous record %q", e.ParentID, id)
	}
	return nil
}

type Loaded struct {
	Header       Header
	Entries      []Entry
	DroppedBytes int
}

func (l Loaded) InterruptedHook() (HookRecord, bool) {
	var running *HookRecord
	for _, e := range l.Entries {
		switch e.Type {
		case RecordHookStarted:
			h := e.Hook
			running = &h
		case RecordHookRun, RecordRunCompleted, RecordRunFailed, RecordRunCancelled:
			running = nil
		}
	}
	if running == nil {
		return HookRecord{}, false
	}
	return *running, true
}

func (l Loaded) LastRunInterrupted() bool {
	interrupted := false
	for _, e := range l.Entries {
		if e.Agent != "" || e.ParentCallID != "" {
			continue
		}
		switch e.Type {
		case RecordUserMessage, RecordAssistantMessage, RecordRunCancelled:
			interrupted = true
		case RecordRunCompleted, RecordRunFailed, RecordForked:
			interrupted = false
		}
	}
	return interrupted
}

func (l Loaded) Recovered(e Entry) Entry {
	for _, r := range slices.Backward(l.Entries) {
		if r.Type == RecordToolRequested && r.CallID == e.CallID && r.ParentCallID == e.ParentCallID {
			e.Action = r.Action
			return e
		}
	}
	return e
}

func (l Loaded) LastActivity() time.Time {
	for _, e := range slices.Backward(l.Entries) {
		if e.RunID != "" {
			return e.Time
		}
	}
	return l.Header.Created
}

func (l Loaded) JustForked() bool {
	return len(l.Entries) > 0 && l.Entries[len(l.Entries)-1].Type == RecordForked
}

func (l Loaded) Model() string {
	for _, e := range slices.Backward(l.Entries) {
		if e.Type == RecordModelChanged {
			return e.Model
		}
	}
	return l.Header.Model
}

const ReadOnlySetting = "read_only"

func (l Loaded) ReadOnly() bool {
	for _, e := range slices.Backward(l.Entries) {
		switch e.Type {
		case RecordReadOnlyChanged:
			return e.ReadOnly
		case RecordConfigSnapshot:
			for _, s := range e.Config {
				if s.Name == ReadOnlySetting {
					return s.Value == "true"
				}
			}
		}
	}
	return false
}

func (l Loaded) Builder() bool {
	for _, e := range slices.Backward(l.Entries) {
		if e.Type == RecordBuilderChanged {
			return e.Builder
		}
	}
	return false
}

type Summary struct {
	ID           string
	Root         string
	Model        string
	Created      time.Time
	LastActivity time.Time
	LastUndo     time.Time
	FirstPrompt  string
	ForkedFrom   string
	Unreadable   error
	Older        bool
}

func (s Summary) Note() string {
	switch {
	case s.Unreadable != nil:
		return s.Unreadable.Error()
	case s.Older:
		return "from an older Zest: it can't be continued"
	case s.ForkedFrom != "":
		return "fork of " + s.ForkedFrom
	}
	return ""
}

func (s Summary) OpeningWords(clean func(string) string) string {
	return strings.Join(strings.Fields(clean(FirstLine(s.FirstPrompt, 0))), " ")
}

func ValidSessionID(id string) bool {
	if id == "" || len(id) > maxSessionIDLength || strings.Contains(id, "..") {
		return false
	}
	for i, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case i > 0 && (r == '-' || r == '_' || r == '.'):
		default:
			return false
		}
	}
	return true
}

func LatestFor(summaries []Summary, root string) (string, bool) {
	var best Summary
	found := false
	for _, s := range summaries {
		if s.Root != root {
			continue
		}
		if !found || s.LastActivity.After(best.LastActivity) || (s.LastActivity.Equal(best.LastActivity) && s.ID > best.ID) {
			best = s
			found = true
		}
	}
	return best.ID, found
}

func FirstLine(text string, maxRunes int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimRight(line, "\r")
	runes := []rune(line)
	if maxRunes > 0 && len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "..."
	}
	return line
}

const ListTime = "2006-01-02 15:04 UTC"

type Retained struct {
	Deleted []string
	Orphans []string
}

func Expired(lastActivity time.Time, retentionDays int, now time.Time) bool {
	if retentionDays <= 0 || lastActivity.IsZero() {
		return false
	}
	return now.Sub(lastActivity) > time.Duration(retentionDays)*24*time.Hour
}
