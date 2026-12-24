package wire

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"
	"time"
)

const silenceLimit = 90 * time.Second

type Silence struct{}

func (Silence) Error() string { return fmt.Sprintf("no data from the API for %s", silenceLimit) }

func (Silence) Timeout() bool { return true }

func (s Silence) Problem(cause error) string {
	if NamesProxy(cause) {
		return ConnectionFailure(cause)
	}
	return s.Error()
}

type SilenceWatch struct {
	timer  *time.Timer
	silent atomic.Bool
}

func WatchSilence(cancel context.CancelCauseFunc) *SilenceWatch {
	w := &SilenceWatch{}
	w.timer = time.AfterFunc(silenceLimit, func() {
		w.silent.Store(true)
		cancel(Silence{})
	})
	return w
}

func (w *SilenceWatch) Silent() bool { return w.silent.Load() }

func (w *SilenceWatch) Stop() { w.timer.Stop() }

func (w *SilenceWatch) Reader(r io.Reader) io.Reader {
	return &activityReader{r: r, timer: w.timer}
}

type activityReader struct {
	r     io.Reader
	timer *time.Timer
}

func (r *activityReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.timer.Reset(silenceLimit)
	}
	return n, err
}
