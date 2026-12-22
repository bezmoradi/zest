package procgroup

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"time"
)

const (
	killWait     = 500 * time.Millisecond
	pollInterval = 20 * time.Millisecond
)

var errStillThere = errors.New("a process is still there after SIGKILL")

func Alive(pgid int) (bool, error) {
	if err := collectAdopted(pgid); err != nil {
		return false, err
	}
	err := syscall.Kill(-pgid, 0)
	switch {
	case err == nil, endingOrForbidden(err):
		return true, nil
	case errors.Is(err, syscall.ESRCH):
		return false, nil
	}
	return false, fmt.Errorf("checking process group %d: %w", pgid, err)
}

func Terminate(pgid int) error {
	err := syscall.Kill(-pgid, syscall.SIGTERM)
	if errors.Is(err, syscall.ESRCH) || endingOrForbidden(err) {
		return nil
	}
	return err
}

func Kill(pgid int) error {
	for deadline := time.Now().Add(killWait); ; time.Sleep(pollInterval) {
		sent := syscall.Kill(-pgid, syscall.SIGKILL)
		if sent != nil && !errors.Is(sent, syscall.ESRCH) && !endingOrForbidden(sent) {
			return sent
		}
		alive, err := Alive(pgid)
		if err != nil || !alive {
			return err
		}
		if time.Now().After(deadline) {
			return stillThere(sent)
		}
	}
}

func KillEach(names map[int]string) error {
	errs := make([]error, 0, len(names))
	var mu sync.Mutex
	var running sync.WaitGroup
	for pgid, name := range names {
		running.Go(func() {
			if err := Kill(pgid); err != nil {
				mu.Lock()
				defer mu.Unlock()
				errs = append(errs, fmt.Errorf("stopping %s: %w", name, err))
			}
		})
	}
	running.Wait()
	return errors.Join(errs...)
}

func stillThere(sent error) error {
	if endingOrForbidden(sent) {
		return fmt.Errorf("%w: %w", errStillThere, sent)
	}
	return errStillThere
}

func endingOrForbidden(err error) bool {
	return errors.Is(err, syscall.EPERM)
}
