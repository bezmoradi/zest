package domain

import "time"

const reopenedAfter = time.Hour

func DateNote(date string) string {
	if date == "" {
		return ""
	}
	return "Zest note: today is " + date + "."
}

func ReopenedNote(last, now time.Time, forked bool) string {
	if now.Sub(last) < reopenedAfter {
		return ""
	}
	what := "the user opened this session again on "
	if forked {
		what = "the user went back to an earlier point of the conversation on "
	}
	return "Zest note: " + what + now.Format(time.DateOnly) + ". Files may have changed since your last turn, so read a file again before you rely on its content."
}
