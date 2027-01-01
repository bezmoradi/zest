package wire

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"
	"time"
)

const (
	DefaultSilenceTimeout = 90 * time.Second
	MinSilenceTimeout     = 10 * time.Second
	MaxSilenceTimeout     = 50 * time.Minute
)

type Silence struct {
	Limit time.Duration
}

func (s Silence) Error() string { return fmt.Sprintf("no data from the API for %s", s.Limit) }

func (Silence) Timeout() bool { return true }

type SilenceWatch struct {
	limit  time.Duration
	timer  *time.Timer
	silent atomic.Bool
}

func WatchSilence(limit time.Duration, cancel context.CancelCauseFunc) *SilenceWatch {
	w := &SilenceWatch{limit: limit}
	w.timer = time.AfterFunc(limit, func() {
		w.silent.Store(true)
		cancel(Silence{Limit: limit})
	})
	return w
}

func (w *SilenceWatch) Silent() bool { return w.silent.Load() }

func (w *SilenceWatch) Problem(cause error) string {
	if NamesProxy(cause) {
		return ConnectionFailure(cause)
	}
	return Silence{Limit: w.limit}.Error()
}

func (w *SilenceWatch) Stop() { w.timer.Stop() }

func (w *SilenceWatch) Reader(r io.Reader) io.Reader {
	return &activityReader{r: r, watch: w}
}

type activityReader struct {
	r     io.Reader
	watch *SilenceWatch
}

func (r *activityReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.watch.timer.Reset(r.watch.limit)
	}
	return n, err
}
