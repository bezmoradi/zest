package wire

import (
	"math/rand/v2"
	"time"
)

const (
	shortestRetryWait = 500 * time.Millisecond
	longestRetryWait  = 8 * time.Second
	retryJitter       = 0.25
)

func RetryWait(failures int, asked time.Duration) time.Duration {
	if asked > 0 {
		return asked
	}
	wait := min(shortestRetryWait<<(failures-1), longestRetryWait)
	return wait - time.Duration(rand.Float64()*retryJitter*float64(wait))
}
