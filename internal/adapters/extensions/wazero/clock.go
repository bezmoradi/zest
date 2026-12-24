package wazero

import (
	"math"
	"time"
)

const (
	fakeClockStep    = int64(time.Millisecond)
	fakeClockStarted = 1640995200
)

type fakeClock struct {
	ran int64
}

func newFakeClock() *fakeClock {
	return &fakeClock{ran: -fakeClockStep}
}

func (c *fakeClock) nanotime() int64 {
	c.sleep(fakeClockStep)
	return c.ran
}

func (c *fakeClock) walltime() (sec int64, nsec int32) {
	now := c.nanotime()
	return fakeClockStarted + now/int64(time.Second), int32(now % int64(time.Second))
}

func (c *fakeClock) sleep(ns int64) {
	if ns > math.MaxInt64-max(c.ran, 0) {
		c.ran = math.MaxInt64
		return
	}
	c.ran += max(ns, 0)
}
