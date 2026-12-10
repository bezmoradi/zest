package domain

import "time"

const Interval = 24 * time.Hour

type Settings struct {
	Enabled     bool
	Interactive bool
}

func (s Settings) Allowed() bool {
	return s.Enabled && s.Interactive
}

func Due(last time.Time, checked bool, now time.Time) bool {
	if !checked || last.After(now) {
		return true
	}
	return now.Sub(last) >= Interval
}
