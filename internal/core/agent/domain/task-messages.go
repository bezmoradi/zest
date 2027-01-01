package domain

import "fmt"

const MaxCorrectionsSentAgainBytes = 32 << 10

func TaskSentAgain(task, corrections []string, savedAsText bool) []string {
	where := "]"
	if savedAsText {
		where = "; the folder named in the old-chat block above holds the full text]"
	}
	kept, left := RecentPrompts(corrections, MaxCorrectionsSentAgainBytes, "[the rest of this message is left out to save room"+where)
	again := append([]string(nil), task...)
	if left > 0 {
		again = append(again, fmt.Sprintf("[%s of this task left out here to save room%s", CountOf(left, "older message", "older messages"), where))
	}
	return append(again, kept...)
}
