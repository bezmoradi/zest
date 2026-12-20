package services

import (
	"errors"
	"io"
	"sync"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

type savedOutput struct {
	store     sessionports.OutputStore
	sessionID string
	callID    string
	original  bool

	mu      sync.Mutex
	file    io.WriteCloser
	path    string
	size    int64
	lastNL  bool
	cut     bool
	err     error
	stopped bool
}

func (s *savedOutput) save(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.err != nil || s.cut {
		return
	}
	if s.file == nil {
		create := s.store.CreateOutput
		if s.original {
			create = s.store.CreateOriginal
		}
		s.file, s.path, s.err = create(s.sessionID, s.callID)
		if s.err != nil {
			return
		}
	}
	if room := domain.SavedOutputCap - s.size; int64(len(p)) > room {
		p, s.cut = p[:room], true
	}
	if len(p) == 0 {
		return
	}
	n, err := s.file.Write(p)
	s.size += int64(n)
	if err != nil {
		s.err = err
		return
	}
	s.lastNL = p[len(p)-1] == '\n'
}

func (s *savedOutput) finish() (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	if s.file == nil {
		return "", false, s.err
	}
	if s.err == nil && s.cut {
		end := domain.SavedOutputCutLine
		if !s.lastNL {
			end = "\n" + end
		}
		_, s.err = io.WriteString(s.file, end)
	}
	s.err = errors.Join(s.err, s.file.Close())
	if s.err != nil {
		return "", false, s.err
	}
	return s.path, s.cut, nil
}
