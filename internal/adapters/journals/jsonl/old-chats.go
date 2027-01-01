package jsonl

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/session/ports"
)

const (
	mainChatFolder    = "old-chat"
	builderChatFolder = "builder-old-chat"
	chatFileFormat    = "%012d" + outputFileSuffix
)

type OldChats struct {
	store *Store
	name  string
}

var _ ports.OldChats = OldChats{}

func (s *Store) OldChats() OldChats {
	return OldChats{store: s, name: mainChatFolder}
}

func (s *Store) BuilderOldChats() OldChats {
	return OldChats{store: s, name: builderChatFolder}
}

func (c OldChats) ChatFolder(sessionID string) (string, error) {
	outputs, err := c.store.OutputFolder(sessionID)
	if err != nil {
		return "", err
	}
	return filepath.Join(outputs, c.name), nil
}

func (c OldChats) SaveChat(sessionID string, compaction int64, text func() string) error {
	dir, err := c.ChatFolder(sessionID)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, fmt.Sprintf(chatFileFormat, compaction))
	if _, err := os.Lstat(path); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("check %s: %w", path, err)
	}
	for _, folder := range []string{filepath.Dir(dir), dir} {
		if err := privateFolder(folder); err != nil {
			return err
		}
	}
	return replaceFile("text", filepath.Join(filepath.Dir(dir), ".old-chat-*"), path, text())
}

func (c OldChats) KeepChats(sessionID string, compactions []int64) error {
	dir, err := c.ChatFolder(sessionID)
	if err != nil {
		return err
	}
	if len(compactions) == 0 {
		return removeOldChat(dir)
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", dir, err)
	}
	kept := make([]string, len(compactions))
	for i, c := range compactions {
		kept[i] = fmt.Sprintf(chatFileFormat, c)
	}
	var failed error
	for _, entry := range entries {
		if !slices.Contains(kept, entry.Name()) {
			failed = errors.Join(failed, removeOldChat(filepath.Join(dir, entry.Name())))
		}
	}
	return failed
}

func removeOldChat(path string) error {
	if err := os.RemoveAll(path); err != nil && !errors.Is(err, syscall.ENOTDIR) {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	return nil
}
