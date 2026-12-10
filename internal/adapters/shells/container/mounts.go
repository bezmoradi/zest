package container

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const maxGitFileBytes = 4096

func gitPaths(root string) []string {
	seen := map[string]bool{}
	add := func(p string) {
		if p != root && within(root, p) {
			seen[p] = true
		}
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && path != root {
				return fs.SkipDir
			}
			return nil
		}
		if d.Name() != ".git" || path == root {
			return nil
		}
		switch {
		case d.IsDir():
			add(path)
			return fs.SkipDir
		case d.Type().IsRegular():
			add(path)
			if target, ok := gitdirOf(path); ok {
				add(target)
			}
		case d.Type()&fs.ModeSymlink != 0:
			if target, err := filepath.EvalSymlinks(path); err == nil {
				add(target)
			}
		}
		return nil
	})
	paths := make([]string, 0, len(seen))
	for p := range seen {
		if _, err := os.Lstat(p); err == nil {
			paths = append(paths, p)
		}
	}
	slices.SortFunc(paths, func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	})
	return paths
}

func gitdirOf(file string) (string, bool) {
	f, err := os.Open(file)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, maxGitFileBytes)
	n, _ := f.Read(buf)
	line, _, _ := strings.Cut(string(buf[:n]), "\n")
	dir, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir:")
	if !ok {
		return "", false
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", false
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(filepath.Dir(file), dir)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	return resolved, true
}

func checkMountPath(p string) error {
	if strings.ContainsAny(p, ",\"\n\r\x00") {
		return fmt.Errorf("%q can't be mounted into a container: its path holds a comma, a quote or a line break", p)
	}
	return nil
}

func mountsBeneath(root string) ([]string, error) {
	if mountInfoFile == "" {
		return nil, nil
	}
	f, err := os.Open(mountInfoFile)
	if err != nil {
		return nil, fmt.Errorf("read the mount table: %w", err)
	}
	defer func() { _ = f.Close() }()
	var found []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 5 {
			continue
		}
		point := unescapeMount(fields[4])
		if point != root && within(root, point) && !slices.Contains(found, point) {
			found = append(found, point)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read the mount table: %w", err)
	}
	return found, nil
}

func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
