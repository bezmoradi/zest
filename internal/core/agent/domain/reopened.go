package domain

import "time"

const ReopenedAfter = time.Hour

func ReopenedNote(at time.Time) string {
	return "Zest note: the user opened this session again on " + at.Format(time.DateOnly) + ". Files may have changed since your last turn, so read a file again before you rely on its content."
}
