package configs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/pelletier/go-toml/v2/unstable"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	entryIndent = "  "
	lockWait    = 10 * time.Second
	lockPoll    = 50 * time.Millisecond
)

func AddAllow(path string, entries []permission.Entry) (User, int, error) {
	for _, e := range entries {
		if err := e.Validate(); err != nil {
			return User{}, 0, fmt.Errorf("%s: %w", e, err)
		}
	}
	target, err := resolveTarget(path)
	if err != nil {
		return User{}, 0, err
	}
	unlock, err := lockFile(target)
	if err != nil {
		return User{}, 0, err
	}
	defer unlock()
	mode, data, err := currentFile(target)
	if err != nil {
		return User{}, 0, err
	}
	old := User{}
	blank := data == nil
	if data != nil {
		doc, err := decodeDoc(path, data)
		if err != nil {
			return User{}, 0, err
		}
		if old, err = validateUser(path, doc); err != nil {
			return User{}, 0, err
		}
		blank = len(doc) == 0
	}
	list := old.Allowlist()
	var added []permission.Entry
	for _, e := range entries {
		if !list.Has(e) && !slices.ContainsFunc(added, e.Equal) {
			added = append(added, e)
		}
	}
	if len(added) == 0 {
		return old, 0, nil
	}
	var updated []byte
	if blank {
		updated = appendBlock(data, newUserFile(added))
	} else if updated, err = insertEntries(data, added); err != nil {
		return User{}, 0, err
	}
	user, err := DecodeUser(path, updated)
	if err != nil {
		return User{}, 0, fmt.Errorf("the updated file would not load, so it was not written: %w", err)
	}
	want := append(slices.Clone(old.Allow), added...)
	if !slices.EqualFunc(user.Allow, want, permission.Entry.Equal) {
		return User{}, 0, errors.New("the updated file would not hold exactly the new entries, so it was not written")
	}
	if err := writeAtomic(target, updated, mode); err != nil {
		return User{}, 0, err
	}
	reloaded, err := LoadUser(path)
	if err != nil {
		return User{}, 0, err
	}
	return reloaded, len(added), nil
}

func resolveTarget(path string) (string, error) {
	target := path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := EnsureDir(filepath.Dir(target)); err != nil {
		return "", fmt.Errorf("creating the config folder: %w", err)
	}
	return target, nil
}

func lockFile(target string) (func(), error) {
	name := target + ".lock"
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening the lock file %s: %w", name, err)
	}
	deadline := time.Now().Add(lockWait)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				_ = f.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return nil, fmt.Errorf("locking %s: %w", name, err)
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("%s is locked by another process, probably another Zest adding an allowlist entry, and was still locked after %s (lock file %s)", target, lockWait, name)
		}
		time.Sleep(lockPoll)
	}
}

func currentFile(target string) (fs.FileMode, []byte, error) {
	info, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return newUserFileMode, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	if !info.Mode().IsRegular() {
		return 0, nil, fmt.Errorf("%s is not a regular file", target)
	}
	data, err := readUserFile(target)
	if err != nil {
		return 0, nil, err
	}
	return info.Mode().Perm(), data, nil
}

func newUserFile(entries []permission.Entry) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "schema_version = %d\n\n[permissions]\nallow = [\n", UserSchemaVersion)
	for _, e := range entries {
		b.WriteString(entryIndent + e.String() + ",\n")
	}
	b.WriteString("]\n")
	return b.Bytes()
}

func appendBlock(data, block []byte) []byte {
	var b bytes.Buffer
	b.Write(data)
	if len(data) > 0 && data[len(data)-1] != '\n' {
		b.WriteByte('\n')
	}
	b.Write(block)
	return b.Bytes()
}

func entryLines(entries []permission.Entry) string {
	var b bytes.Buffer
	for _, e := range entries {
		b.WriteString(entryIndent + e.String() + ",\n")
	}
	return b.String()
}

type allowSite struct {
	inTable  bool
	hasTable bool
	open     int
	close    int
	found    bool
}

func locateAllow(data []byte) (allowSite, error) {
	var site allowSite
	p := unstable.Parser{}
	p.Reset(data)
	var table []string
	for p.NextExpression() {
		expr := p.Expression()
		switch expr.Kind {
		case unstable.Table:
			table = keyParts(expr.Key())
			if slices.Equal(table, []string{"permissions"}) {
				site.hasTable = true
			}
		case unstable.ArrayTable:
			table = append(keyParts(expr.Key()), "[]")
		case unstable.KeyValue:
			full := append(slices.Clone(table), keyParts(expr.Key())...)
			if slices.Equal(full, []string{"permissions"}) {
				return site, errors.New("the [permissions] table is written inline; add the entry by hand")
			}
			if !slices.Equal(full, []string{"permissions", "allow"}) {
				continue
			}
			if expr.Value().Kind != unstable.Array {
				return site, errors.New("permissions.allow is not an array")
			}
			end := int(expr.Raw.Offset + expr.Raw.Length)
			if end < 1 || end > len(data) || data[end-1] != ']' {
				return site, errors.New("couldn't find the end of the allow array")
			}
			open, err := arrayOpen(data, int(expr.Raw.Offset), end)
			if err != nil {
				return site, err
			}
			site.found, site.open, site.close = true, open, end-1
			site.inTable = slices.Equal(table, []string{"permissions"})
		}
	}
	if err := p.Error(); err != nil {
		return site, err
	}
	return site, nil
}

func keyParts(it unstable.Iterator) []string {
	var parts []string
	for it.Next() {
		parts = append(parts, string(it.Node().Data))
	}
	return parts
}

func arrayOpen(data []byte, start, end int) (int, error) {
	i := start
	for i < end {
		switch data[i] {
		case '"', '\'':
			j, err := skipString(data, i, end)
			if err != nil {
				return 0, err
			}
			i = j
			continue
		case '=':
			j := i + 1
			for j < end && (data[j] == ' ' || data[j] == '\t') {
				j++
			}
			if j < end && data[j] == '[' {
				return j, nil
			}
			return 0, errors.New("couldn't find the start of the allow array")
		}
		i++
	}
	return 0, errors.New("couldn't find the start of the allow array")
}

func skipString(data []byte, i, end int) (int, error) {
	q := data[i]
	if i+2 < end && data[i+1] == q && data[i+2] == q {
		closing := []byte{q, q, q}
		j := i + 3
		for j < end {
			if q == '"' && data[j] == '\\' {
				j += 2
				continue
			}
			if bytes.HasPrefix(data[j:end], closing) {
				j += 3
				for j < end && data[j] == q {
					j++
				}
				return j, nil
			}
			j++
		}
		return 0, errors.New("unterminated string")
	}
	j := i + 1
	for j < end {
		switch {
		case q == '"' && data[j] == '\\':
			j += 2
			continue
		case data[j] == q:
			return j + 1, nil
		case data[j] == '\n':
			return 0, errors.New("unterminated string")
		}
		j++
	}
	return 0, errors.New("unterminated string")
}

type arrayShape struct {
	lastEnd  int
	hasValue bool
	trailing bool
}

func scanArray(data []byte, open, closeAt int) (arrayShape, error) {
	var shape arrayShape
	depth := 0
	i := open + 1
	for i < closeAt {
		c := data[i]
		switch {
		case c == '"' || c == '\'':
			j, err := skipString(data, i, closeAt)
			if err != nil {
				return shape, err
			}
			i = j
			if depth == 0 {
				shape.lastEnd, shape.hasValue, shape.trailing = i, true, false
			}
			continue
		case c == '#':
			for i < closeAt && data[i] != '\n' {
				i++
			}
			continue
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			depth--
			if depth < 0 {
				return shape, errors.New("unbalanced allow array")
			}
			if depth == 0 {
				shape.lastEnd, shape.hasValue, shape.trailing = i+1, true, false
			}
		case c == ',' && depth == 0:
			shape.trailing = true
		}
		i++
	}
	if depth != 0 {
		return shape, errors.New("unbalanced allow array")
	}
	return shape, nil
}

func insertEntries(data []byte, entries []permission.Entry) ([]byte, error) {
	site, err := locateAllow(data)
	if err != nil {
		return nil, fmt.Errorf("couldn't update the allow array: %w", err)
	}
	lines := entryLines(entries)
	if !site.found {
		block := "allow = [\n" + lines + "]\n"
		if !site.hasTable {
			block = "\n[permissions]\n" + block
		}
		return appendBlock(data, []byte(block)), nil
	}
	shape, err := scanArray(data, site.open, site.close)
	if err != nil {
		return nil, fmt.Errorf("couldn't update the allow array: %w", err)
	}
	insertAt := site.close
	lineStart := bytes.LastIndexByte(data[:site.close], '\n') + 1
	prefix := "\n"
	if lineStart > site.open && len(bytes.TrimLeft(data[lineStart:site.close], " \t")) == 0 {
		insertAt, prefix = lineStart, ""
	}
	var b bytes.Buffer
	if shape.hasValue && !shape.trailing {
		b.Write(data[:shape.lastEnd])
		b.WriteByte(',')
		b.Write(data[shape.lastEnd:insertAt])
	} else {
		b.Write(data[:insertAt])
	}
	b.WriteString(prefix + lines)
	b.Write(data[insertAt:])
	return b.Bytes(), nil
}

func writeAtomic(target string, data []byte, mode fs.FileMode) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	done := false
	defer func() {
		if !done {
			_ = tmp.Close()
			_ = os.Remove(name)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, target); err != nil {
		_ = os.Remove(name)
		done = true
		return err
	}
	done = true
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
