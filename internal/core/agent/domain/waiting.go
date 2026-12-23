package domain

import (
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const shortestShownWait = 2 * time.Second

func ShowsWait(w conversation.Wait) bool {
	return w.For >= shortestShownWait
}

type RetryWait struct {
	Cause conversation.ErrorKind
	Until time.Time
}

func NewRetryWait(w conversation.Wait) RetryWait {
	return RetryWait{Cause: w.Cause, Until: time.Now().Add(w.For)}
}

func (w RetryWait) Notice(now time.Time) (string, bool) {
	left := w.Until.Sub(now)
	if left <= 0 {
		return "", false
	}
	return WaitNotice(w.Cause, left), true
}

func WaitNotice(cause conversation.ErrorKind, left time.Duration) string {
	reason := cause.String()
	switch cause {
	case conversation.ErrorRateLimit:
		reason = "rate limited"
	case conversation.ErrorOverloaded:
		reason = "the API is overloaded"
	case conversation.ErrorConflict, conversation.ErrorInvalidRequest:
		reason = "the API couldn't take the request yet"
	}
	return reason + ", trying again in " + FormatElapsed(left+time.Second-time.Nanosecond)
}
