package jsonl

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	outputFileSuffix = ".txt"
	hashedPrefix     = "sha256-"
)

var safeName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func (s *Store) OutputFolder(sessionID string) (string, error) {
	if !domain.ValidSessionID(sessionID) {
		return "", fmt.Errorf("%q is %w", sessionID, domain.ErrInvalidID)
	}
	return filepath.Join(s.real, sessionID+outputSuffix), nil
}

func (s *Store) CreateOutput(sessionID, callID string) (io.WriteCloser, string, error) {
	dir, err := s.OutputFolder(sessionID)
	if err != nil {
		return nil, "", err
	}
	return createPrivate(dir, callID)
}

func (s *Store) CreateOriginal(sessionID, callID string) (io.WriteCloser, string, error) {
	if !domain.ValidSessionID(sessionID) {
		return nil, "", fmt.Errorf("%q is %w", sessionID, domain.ErrInvalidID)
	}
	if err := privateFolder(s.originals); err != nil {
		return nil, "", err
	}
	return createPrivate(filepath.Join(s.originals, sessionID), callID)
}

func outputName(callID string) string {
	if safeName.MatchString(callID) {
		return callID
	}
	sum := sha256.Sum256([]byte(callID))
	return hashedPrefix + hex.EncodeToString(sum[:])
}

func createPrivate(dir, callID string) (io.WriteCloser, string, error) {
	if err := privateFolder(dir); err != nil {
		return nil, "", err
	}
	f, path, err := createUnused(filepath.Join(dir, outputName(callID)))
	if err != nil {
		return nil, "", fmt.Errorf("create %s: %w", path, err)
	}
	if err := f.Chmod(0o600); err != nil {
		return nil, "", fmt.Errorf("make %s private: %w", path, closeAfter(f, err))
	}
	return f, path, nil
}

func createUnused(name string) (f *os.File, path string, err error) {
	path = name + outputFileSuffix
	for used := 1; ; path = name + "-" + strconv.Itoa(used) + outputFileSuffix {
		f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
		if !errors.Is(err, fs.ErrExist) {
			return f, path, err
		}
		used++
	}
}

func privateFolder(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("create the output folder %s: %w", dir, err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("check the output folder %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("the output folder %s is not a folder", dir)
	}
	if info.Mode().Perm() != 0o700 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("make the output folder %s private: %w", dir, err)
		}
	}
	return nil
}

func privateOutputs(dir string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check the output folder %s: %w", dir, err)
	}
	if !info.IsDir() {
		return nil
	}
	if err := privateFolder(dir); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read the output folder %s: %w", dir, err)
	}
	for _, entry := range entries {
		if name := entry.Name(); entry.IsDir() && (name == mainChatFolder || name == builderChatFolder) {
			if err := privateOutputs(filepath.Join(dir, name)); err != nil {
				return err
			}
			continue
		}
		if !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("check %s: %w", path, err)
		}
		if info.Mode().Perm() != 0o600 {
			if err := os.Chmod(path, 0o600); err != nil {
				return fmt.Errorf("make %s private: %w", path, err)
			}
		}
	}
	return nil
}

func closeAfter(f *os.File, err error) error {
	if cerr := f.Close(); cerr != nil {
		return fmt.Errorf("%w; closing it failed too: %w", err, cerr)
	}
	return err
}
