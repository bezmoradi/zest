package domain

import (
	"errors"
	"strings"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

var ErrNoForkPoint = errors.New("this session has no earlier prompt to fork from")

type PromptPlace struct {
	Session string
	Seq     int64
}

type PastPrompt struct {
	Text   string
	Places []PromptPlace
}

type ForkPoint struct {
	N      int
	Seq    int64
	Time   time.Time
	Text   string
	Images []conversation.Image
}

func (p ForkPoint) FirstLine() string {
	line, _, _ := strings.Cut(strings.TrimSpace(p.Text), "\n")
	return line
}

func ForkPoints(entries []Entry, typedText func(string) string) []ForkPoint {
	var out []ForkPoint
	for _, e := range entries {
		if e.Type != RecordUserMessage || e.ParentCallID != "" {
			continue
		}
		text := e.Typed
		if text == "" {
			text = StripContextBlocks(typedText(e.Text))
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		out = append(out, ForkPoint{N: len(out) + 1, Seq: e.Seq, Time: e.Time, Text: text, Images: e.Images})
	}
	return out
}

func ForkEntries(entries []Entry, at int64, undone string, forkedAt time.Time) []Entry {
	var out []Entry
	runs := map[string]bool{}
	pending, later := "", ""
	for _, e := range entries {
		if e.Seq >= at {
			if e.Type == RecordUndo && runs[e.Undo.ID] {
				later = JoinNotices(later, e.Text)
			}
			continue
		}
		switch e.Type {
		case RecordForked:
			pending = e.Text
			continue
		case RecordPolicyChanged:
			continue
		case RecordUserMessage:
			if e.ParentCallID == "" {
				pending = ""
			}
		case RecordUndo:
			pending = JoinNotices(pending, e.Text)
		}
		if e.RunID != "" {
			runs[e.RunID] = true
		}
		out = append(out, e)
	}
	return append(out, Entry{Type: RecordForked, Time: forkedAt, Text: JoinNotices(JoinNotices(pending, later), undone)})
}
