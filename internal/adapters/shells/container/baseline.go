package container

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/contain"
)

const (
	baselineFolder  = "isolate"
	baselineDirMode = 0o700
	baselineMode    = 0o600
	startupCall     = "found-at-start"
	stateOpen       = "open"
	stateClosed     = "closed"
)

func baselinePath(stateDir, root string) string {
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(stateDir, baselineFolder, hex.EncodeToString(sum[:]))
}

func loadBaseline(file, root string) (map[string]fs.FileMode, bool, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("reading the .git list an earlier isolated session saved in %s: %w", file, err)
	}
	damaged := func(n int) error {
		return fmt.Errorf("the .git list an earlier isolated session saved in %s is damaged at line %d; look at the project's .git entries with ls, then delete that file", file, n)
	}
	entries := map[string]fs.FileMode{}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	if !scanner.Scan() {
		return nil, false, damaged(1)
	}
	var open bool
	switch scanner.Text() {
	case stateOpen:
		open = true
	case stateClosed:
	default:
		return nil, false, damaged(1)
	}
	for n := 2; scanner.Scan(); n++ {
		kind, quoted, ok := strings.Cut(scanner.Text(), " ")
		path, err := strconv.Unquote(quoted)
		mode, known := map[string]fs.FileMode{"d": fs.ModeDir, "f": 0, "l": fs.ModeSymlink, "o": fs.ModeIrregular}[kind]
		if !ok || err != nil || !known || !filepath.IsAbs(path) || !contain.Within(root, path) || path == root {
			return nil, false, damaged(n)
		}
		entries[path] = mode
	}
	if err := scanner.Err(); err != nil {
		return nil, false, fmt.Errorf("reading the .git list in %s: %w", file, err)
	}
	return entries, open, nil
}

func saveBaseline(file string, entries map[string]fs.FileMode, open bool) (err error) {
	if err := os.MkdirAll(filepath.Dir(file), baselineDirMode); err != nil {
		return fmt.Errorf("saving the project's .git list: %w", err)
	}
	var b strings.Builder
	if open {
		b.WriteString(stateOpen + "\n")
	} else {
		b.WriteString(stateClosed + "\n")
	}
	for _, path := range byDepth(slices.Collect(maps.Keys(entries))) {
		b.WriteString(baselineKind(entries[path]) + " " + strconv.Quote(path) + "\n")
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".baseline-*.tmp")
	if err != nil {
		return fmt.Errorf("saving the project's .git list: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, removeIfThere(tmp.Name()))
		}
	}()
	if err := tmp.Chmod(baselineMode); err != nil {
		return errors.Join(fmt.Errorf("saving the project's .git list: %w", err), tmp.Close())
	}
	if _, err := tmp.WriteString(b.String()); err != nil {
		return errors.Join(fmt.Errorf("saving the project's .git list: %w", err), tmp.Close())
	}
	if err := tmp.Sync(); err != nil {
		return errors.Join(fmt.Errorf("saving the project's .git list: %w", err), tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("saving the project's .git list: %w", err)
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		return fmt.Errorf("saving the project's .git list: %w", err)
	}
	return nil
}

func removeIfThere(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func baselineKind(mode fs.FileMode) string {
	switch {
	case mode.IsDir():
		return "d"
	case mode&fs.ModeSymlink != 0:
		return "l"
	case mode.IsRegular():
		return "f"
	}
	return "o"
}

func compareGit(old map[string]fs.FileMode, now gitScan, callID, since string) (map[string]fs.FileMode, []string) {
	kept := maps.Clone(now.entries)
	var changes []string
	for _, path := range byDepth(slices.Collect(maps.Keys(now.entries))) {
		mode := now.entries[path]
		if was, ok := old[path]; ok {
			if baselineKind(was) != baselineKind(mode) {
				changes = append(changes, fmt.Sprintf("%s, found %s, changed type", path, since))
			}
			continue
		}
		dest, err := quarantine(path, callID)
		if err != nil {
			changes = append(changes, fmt.Sprintf("%s appeared %s, and Zest couldn't move it aside: %v", path, since, err))
			continue
		}
		delete(kept, path)
		changes = append(changes, fmt.Sprintf("%s appeared %s, so Zest moved it to %s", path, since, dest))
	}
	for _, path := range byDepth(slices.Collect(maps.Keys(old))) {
		if _, ok := now.entries[path]; !ok && !slices.ContainsFunc(now.blocked, func(b string) bool { return contain.Within(b, path) }) {
			changes = append(changes, fmt.Sprintf("%s, found %s, is gone", path, since))
		}
	}
	for _, dir := range now.blocked {
		changes = append(changes, fmt.Sprintf("Zest can't list %s, so it can't tell whether a command made a .git in it", dir))
	}
	return kept, changes
}

func checkBaseline(file, root string, scan gitScan) error {
	old, open, err := loadBaseline(file, root)
	if err != nil {
		return err
	}
	if !open {
		return saveBaseline(file, scan.entries, false)
	}
	kept, changes := compareGit(old, scan, startupCall, "while an isolated command ran unwatched")
	if err := saveBaseline(file, kept, false); err != nil {
		return err
	}
	if len(changes) == 0 {
		return nil
	}
	return fmt.Errorf("the project's .git entries changed while no isolated session watched them, as when Zest stopped during a command: %s; look at it with ls and cat, never with git, whose settings can run programs, then start Zest again", strings.Join(changes, "; "))
}
