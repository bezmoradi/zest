package domain

import (
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	detailSeparator  = "; "
	autopilotAsks    = "autopilot asks: "
	readOnlyFile     = "a read-only file, which the edit replaces anyway"
	maxSubjectRunes  = 80
	subjectHeadRunes = 24
)

type Hold struct {
	reason   asks.Reason
	kindless string
	subject  string
	readOnly bool
}

func HoldFor(reason asks.Reason) Hold {
	return Hold{reason: reason}
}

func (s Spot) hold(reason asks.Reason, subject string) Hold {
	return HoldOn(s.worded(reason), subject).When(s.Kinds)
}

func (s Spot) HoldFor(reason asks.Reason) Hold {
	return HoldFor(s.worded(reason)).When(s.Kinds)
}

func (s Spot) worded(reason asks.Reason) asks.Reason {
	if other, renamed := s.words[reason]; renamed {
		return other
	}
	return reason
}

func HoldOn(reason asks.Reason, subject string) Hold {
	return Hold{reason: reason, subject: shortSubject(subject)}
}

func (h Hold) Asks() bool {
	return h != Hold{}
}

func (h Hold) When(kinds asks.Set) Hold {
	if h.kindless == "" && !kinds.Has(h.reason.Kind()) {
		return Hold{}
	}
	return h
}

func (h Hold) Kind() asks.Kind {
	return h.reason.Kind()
}

func (h Hold) Is(reason asks.Reason) bool {
	return h.reason == reason
}

func (h Hold) TooLong() bool {
	return h.kindless == ExhaustedAsks
}

func (h Hold) about(subject string) Hold {
	if h.Asks() {
		h.subject = shortSubject(subject)
	}
	return h
}

func (h Hold) AlsoReadOnly() Hold {
	h.readOnly = true
	return h
}

func (h Hold) Why() string {
	why := h.reason.Text() + h.kindless
	if h.subject != "" {
		why += ": " + h.subject
	}
	if h.readOnly {
		why += detailSeparator + readOnlyFile
	}
	return why
}

func (h Hold) String() string {
	if !h.Asks() {
		return ""
	}
	return autopilotAsks + h.Why()
}

func about(why, subject string) string {
	return why + ": " + shortSubject(subject)
}

func shortSubject(subject string) string {
	subject = Written(subject)
	if line, _, more := strings.Cut(subject, "\n"); more {
		subject = line + "…"
	}
	if runes := []rune(subject); len(runes) > maxSubjectRunes {
		subject = string(runes[:subjectHeadRunes]) + "…" + string(runes[len(runes)-(maxSubjectRunes-subjectHeadRunes):])
	}
	return subject
}

func AutopilotHold(detail string) (string, bool) {
	parts := strings.Split(detail, detailSeparator)
	for i, part := range parts {
		if !strings.HasPrefix(part, autopilotAsks) {
			continue
		}
		if i+1 < len(parts) && parts[i+1] == readOnlyFile {
			return part + detailSeparator + readOnlyFile, true
		}
		return part, true
	}
	return "", false
}
