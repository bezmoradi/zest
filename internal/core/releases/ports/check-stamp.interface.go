package ports

import "time"

type CheckStamp interface {
	Last() (at time.Time, checked bool, err error)
	Record(at time.Time) error
}
