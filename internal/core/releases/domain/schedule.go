package domain

import "time"

const Interval = 24 * time.Hour

func Due(last time.Time, checked bool, now time.Time) bool {
	if !checked || last.After(now) {
		return true
	}
	return now.Sub(last) >= Interval
}
