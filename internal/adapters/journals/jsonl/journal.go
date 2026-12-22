package jsonl

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/session/domain"
	"github.com/bezmoradi/zest/internal/core/session/ports"
)

var errEarlierWrite = errors.New("an earlier write to the journal failed, so it takes no more records")

type stoppedError struct{ err error }

func (e *stoppedError) Error() string { return e.err.Error() }

func (e *stoppedError) Unwrap() []error { return []error{domain.ErrJournalStopped, e.err} }

type Journal struct {
	mu     sync.Mutex
	file   *os.File
	lock   *os.File
	id     string
	seq    int64
	lastID string
	cutAt  int64
	broken bool
	closed bool
}

var _ ports.Journal = (*Journal)(nil)

func (j *Journal) Append(e domain.Entry) (int64, error) {
	return j.append(e, false)
}

func (j *Journal) AppendSync(e domain.Entry) error {
	_, err := j.append(e, true)
	return err
}

func (j *Journal) append(e domain.Entry, sync bool) (int64, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return 0, errors.New("the journal is closed")
	}
	if j.broken {
		return 0, &stoppedError{err: errEarlierWrite}
	}
	if err := j.dropCutLine(); err != nil {
		return 0, j.stop(err)
	}
	e.Time = time.Now().UTC()
	if err := j.write(e, sync); err != nil {
		return 0, err
	}
	return j.seq, nil
}

func (j *Journal) write(e domain.Entry, sync bool) error {
	e.Seq = j.seq + 1
	e.ID = newRecordID()
	e.ParentID = j.lastID
	line, err := encodeEntry(e)
	if err != nil {
		return fmt.Errorf("encode %s record: %w", e.Type, err)
	}
	if _, err := j.file.Write(line); err != nil {
		return j.stop(fmt.Errorf("write %s record: %w", e.Type, err))
	}
	if sync {
		if err := j.file.Sync(); err != nil {
			return j.stop(fmt.Errorf("sync %s record: %w", e.Type, err))
		}
	}
	j.seq = e.Seq
	j.lastID = e.ID
	return nil
}

func (j *Journal) stop(err error) error {
	j.broken = true
	return &stoppedError{err: err}
}

func (j *Journal) dropCutLine() error {
	if j.cutAt == 0 {
		return nil
	}
	if err := j.file.Truncate(j.cutAt); err != nil {
		return fmt.Errorf("session %s: drop the incomplete last line: %w", j.id, err)
	}
	if err := j.file.Sync(); err != nil {
		return fmt.Errorf("session %s: sync after dropping the incomplete last line: %w", j.id, err)
	}
	j.cutAt = 0
	return nil
}

func (j *Journal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil
	}
	j.closed = true
	syncErr := j.file.Sync()
	closeErr := j.file.Close()
	return errors.Join(syncErr, closeErr, unlock(j.lock, j.id))
}

func newRecordID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
