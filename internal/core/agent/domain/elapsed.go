package domain

import (
	"fmt"
	"time"
)

func FormatElapsed(d time.Duration) string {
	total := int64(d / time.Second)
	const minute, hour, day = 60, 60 * 60, 24 * 60 * 60
	switch {
	case total < minute:
		return fmt.Sprintf("%ds", max(total, 0))
	case total < hour:
		return fmt.Sprintf("%dm %02ds", total/minute, total%minute)
	case total < day:
		return fmt.Sprintf("%dh %02dm", total/hour, total%hour/minute)
	}
	return fmt.Sprintf("%dd %02dh", total/day, total%day/hour)
}
