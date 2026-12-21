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

var errBroken = errors.New("an earlier write to the journal failed, so it takes no more records")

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

func (j *Journal) Append(e domain.Entry) error {
	return j.append(e, false)
}

func (j *Journal) AppendSync(e domain.Entry) error {
	return j.append(e, true)
}

func (j *Journal) append(e domain.Entry, sync bool) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return errors.New("the journal is closed")
	}
	if j.broken {
		return errBroken
	}
	if err := j.dropCutLine(); err != nil {
		j.broken = true
		return err
	}
	e.Time = time.Now().UTC()
	return j.write(e, sync)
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
		j.broken = true
		return fmt.Errorf("write %s record: %w", e.Type, err)
	}
	if sync {
		if err := j.file.Sync(); err != nil {
			j.broken = true
			return fmt.Errorf("sync %s record: %w", e.Type, err)
		}
	}
	j.seq = e.Seq
	j.lastID = e.ID
	return nil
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
