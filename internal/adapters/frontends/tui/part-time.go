package tui

import "time"

const (
	clockShown = "15:04"
	noTime     = "-"
)

func timeShown(at, now time.Time) string {
	if at.IsZero() {
		return noTime
	}
	at, now = at.Local(), now.Local()
	switch at.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
		return "today " + at.Format(clockShown)
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return "yesterday " + at.Format(clockShown)
	}
	return at.Format(time.DateOnly + " " + clockShown)
}
