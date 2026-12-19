package jsonl

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const reviewTimeLayout = "20060102-150405"

func (s *Store) CreateReview(sessionID string) (io.WriteCloser, string, error) {
	if !domain.ValidSessionID(sessionID) {
		return nil, "", fmt.Errorf("%q is %w", sessionID, domain.ErrInvalidID)
	}
	if err := privateFolder(s.reviews); err != nil {
		return nil, "", err
	}
	dir := filepath.Join(s.reviews, sessionID)
	if err := privateFolder(dir); err != nil {
		return nil, "", err
	}
	stamp := time.Now().UTC().Format(reviewTimeLayout)
	for n := 1; n <= 100; n++ {
		name := stamp + ".md"
		if n > 1 {
			name = fmt.Sprintf("%s-%d.md", stamp, n)
		}
		path := filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return nil, "", fmt.Errorf("create %s: %w", path, err)
		}
		if err := f.Chmod(0o600); err != nil {
			return nil, "", fmt.Errorf("make %s private: %w", path, closeAfter(f, err))
		}
		return f, path, nil
	}
	return nil, "", fmt.Errorf("create a review file in %s: 100 files already carry the time %s", dir, stamp)
}
