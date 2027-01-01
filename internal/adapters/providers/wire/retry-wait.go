package wire

import (
	"math/rand/v2"
	"time"
)

const (
	shortestRetryWait = 500 * time.Millisecond
	retryDoublings    = 4
	retryJitter       = 0.25

	defaultMaxRetryWait = 60 * time.Second
	maxRetryWaitLimit   = 50 * time.Minute
)

func RetryWait(failures int, asked time.Duration) time.Duration {
	if asked > 0 {
		return asked
	}
	wait := shortestRetryWait << min(failures-1, retryDoublings)
	return wait - time.Duration(rand.Float64()*retryJitter*float64(wait))
}
