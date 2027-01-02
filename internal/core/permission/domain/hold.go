package domain

import "strings"

const (
	detailSeparator = "; "
	autopilotAsks   = "autopilot asks: "
	readOnlyFile    = "a read-only file, which the edit replaces anyway"

	maxSubjectRunes  = 80
	subjectHeadRunes = 24
)

func HoldBecause(why string) string {
	return autopilotAsks + why
}

func AutopilotHold(detail string) (string, bool) {
	for part := range strings.SplitSeq(detail, detailSeparator) {
		if strings.HasPrefix(part, autopilotAsks) {
			return part, true
		}
	}
	return "", false
}

func shortSubject(subject string) string {
	if line, _, more := strings.Cut(subject, "\n"); more {
		subject = line + "…"
	}
	if runes := []rune(subject); len(runes) > maxSubjectRunes {
		subject = string(runes[:subjectHeadRunes]) + "…" + string(runes[len(runes)-(maxSubjectRunes-subjectHeadRunes):])
	}
	return subject
}
