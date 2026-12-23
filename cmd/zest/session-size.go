package main

import (
	"errors"
	"io/fs"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/journals/jsonl"
	"github.com/bezmoradi/zest/internal/adapters/loggers/trace"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	parallelSizes  = 8
	diskBlockBytes = 512
)

type sessionSize struct {
	bytes int64
	err   error
}

func (s sessionSize) shown() string {
	if s.err != nil {
		return "-"
	}
	return conversation.FormatSize(int(s.bytes))
}

func sessionSizes(store *jsonl.Store, paths configs.Paths, sessions []session.Summary) []sessionSize {
	sizes := make([]sessionSize, len(sessions))
	free := make(chan struct{}, parallelSizes)
	var wg sync.WaitGroup
	for i, s := range sessions {
		free <- struct{}{}
		wg.Go(func() {
			defer func() { <-free }()
			sizes[i].bytes, sizes[i].err = sizeOfSession(store, paths, s.ID)
		})
	}
	wg.Wait()
	return sizes
}

func sizeOfSession(store *jsonl.Store, paths configs.Paths, id string) (int64, error) {
	files, err := store.Files(id)
	if err != nil {
		return 0, err
	}
	return diskUse(append(files, filepath.Join(paths.Snapshots(), id), trace.FilePath(paths.Logs(), id)))
}

func diskUse(paths []string) (int64, error) {
	var total int64
	for _, path := range paths {
		err := filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			info, err := entry.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			stat, ok := info.Sys().(*syscall.Stat_t)
			if !ok {
				return errors.New("the system doesn't say how much space its files take")
			}
			total += stat.Blocks * diskBlockBytes
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}
