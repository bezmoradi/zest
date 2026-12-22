package main

import (
	"errors"
	"io"
	"slices"
	"sync/atomic"
	"time"
)

const unreadAfter = time.Second

var errUnread = errors.New("nothing reads it")

type hurriedWriter struct {
	w     io.Writer
	stuck atomic.Bool
}

type written struct {
	n   int
	err error
}

func (h *hurriedWriter) Write(p []byte) (int, error) {
	if h.stuck.Load() {
		return 0, errUnread
	}
	kept := slices.Clone(p)
	done := make(chan written, 1)
	go func() {
		n, err := h.w.Write(kept)
		done <- written{n, err}
	}()
	select {
	case result := <-done:
		return result.n, result.err
	case <-time.After(unreadAfter):
		h.stuck.Store(true)
		return 0, errUnread
	}
}
