package domain

import (
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const shortestShownWait = 2 * time.Second

func ShowsWait(w conversation.Wait) bool {
	return w.For >= shortestShownWait
}

func WaitNotice(cause conversation.ErrorKind, left time.Duration) string {
	reason := cause.String()
	switch cause {
	case conversation.ErrorRateLimit:
		reason = "rate limited"
	case conversation.ErrorOverloaded:
		reason = "the API is overloaded"
	}
	return reason + ", trying again in " + FormatElapsed(left+time.Second-time.Nanosecond)
}
