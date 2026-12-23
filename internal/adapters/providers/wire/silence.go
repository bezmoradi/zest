package wire

import (
	"fmt"
	"time"
)

type Silence struct {
	For time.Duration
}

func (s Silence) Error() string { return fmt.Sprintf("no data from the API for %s", s.For) }

func (Silence) Timeout() bool { return true }

func (s Silence) Problem(cause error) string {
	if NamesProxy(cause) {
		return ConnectionFailure(cause)
	}
	return s.Error()
}
