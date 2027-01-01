package container

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	maxGitConfigBytes = 1 << 20
	maxIncludeDepth   = 10
	QuarantinePrefix  = "zest-quarantined-git-"
)

type gitScan struct {
	entries map[string]fs.FileMode
	blocked []string
}

func scanGit(root string) (gitScan, error) {
	s := gitScan{entries: map[string]fs.FileMode{}}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d == nil || d.IsDir() {
				if mayHide(path) {
					s.blocked = append(s.blocked, path)
				}
				return fs.SkipDir
			}
			return nil
		}
		if !permission.SameName(d.Name(), ".git") || path == root {
			return nil
		}
		s.entries[path] = d.Type()
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		return gitScan{}, fmt.Errorf("looking for .git folders and files under %s: %w", root, err)
	}
	return s, nil
}

func mayHide(dir string) bool {
	info, err := os.Lstat(dir)
	if err != nil {
		return true
	}
	uid, _ := hostUser()
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) == uid {
		return true
	}
	return unix.Access(dir, unix.W_OK|unix.X_OK) == nil
}

type protector struct {
	root    string
	seen    map[string]bool
	visited map[string]bool
}

func protectedPaths(root string, scan gitScan) ([]string, error) {
	if len(scan.blocked) > 0 {
		return nil, refuse("can't list %s, which you own or could write into, so a .git a command made there couldn't be found; make it readable or move it out of the project", scan.blocked[0])
	}
	p := &protector{root: root, seen: map[string]bool{}, visited: map[string]bool{}}
	for _, path := range byDepth(slices.Collect(maps.Keys(scan.entries))) {
		mode := scan.entries[path]
		switch {
		case mode&fs.ModeSymlink != 0:
			return nil, refuse("%s is a symbolic link, which can't be made read-only, so a command could point it at a repository of its own; replace it with the folder itself or a .git file", path)
		case mode.IsDir():
			p.add(path)
			if err := p.repository(path, filepath.Dir(path)); err != nil {
				return nil, err
			}
		case mode.IsRegular():
			p.add(path)
			gitdir, ok, err := p.gitdirOf(path)
			if err != nil {
				return nil, err
			}
			if ok {
				if err := p.repository(gitdir, filepath.Dir(path)); err != nil {
					return nil, err
				}
			}
		}
	}
	if err := p.enclosing(); err != nil {
		return nil, err
	}
	return byDepth(slices.Collect(maps.Keys(p.seen))), nil
}

func (p *protector) add(path string) {
	p.seen[path] = true
}

func (p *protector) place(path, what string) (string, bool, error) {
	written := path
	path = filepath.Clean(path)
	if !contain.Within(p.root, path) {
		if rel, ok := contain.RelByIdentity(p.root, path); ok {
			if written == path {
				written = filepath.Join(p.root, rel)
			}
			path = filepath.Join(p.root, rel)
		}
	}
	real, err := filepath.EvalSymlinks(written)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return "", false, fmt.Errorf("%s names %s, which Zest can't resolve: %w", what, path, err)
	}
	if contain.Within(p.root, path) {
		switch {
		case path == p.root:
			return "", false, refuse("%s names the project folder itself, which can't be made read-only", what)
		case missing:
			return "", false, refuse("%s names %s inside the project, which doesn't exist, so a command could create it; create it or change the setting", what, path)
		case real != path:
			return "", false, refuse("%s names %s inside the project through a symbolic link, which a command could change", what, path)
		}
		p.add(path)
		return path, true, nil
	}
	if missing {
		return "", false, nil
	}
	if below, inside := contain.Respelled(real, []string{p.root}); inside {
		real = below
		if real == p.root {
			return "", false, refuse("%s names the project folder itself, which can't be made read-only", what)
		}
		p.add(real)
	}
	return real, true, nil
}

func (p *protector) gitdirOf(file string) (string, bool, error) {
	dir, ok, err := gitdirIn(file)
	if err != nil || !ok {
		return "", false, err
	}
	return p.place(dir, "the .git file "+file)
}

func gitdirIn(file string) (string, bool, error) {
	content, ok, err := gitFile(file)
	if err != nil || !ok {
		return "", false, err
	}
	dir, ok := permission.GitDirLine(content)
	if !ok {
		return "", false, nil
	}
	return permission.GitPath(filepath.Dir(file), dir), true, nil
}

func (p *protector) repository(gitdir, worktree string) error {
	files := []string{filepath.Join(gitdir, "config"), filepath.Join(gitdir, "config.worktree")}
	content, _, err := gitFile(filepath.Join(gitdir, "commondir"))
	if err != nil {
		return err
	}
	if common, ok := permission.CommonDirLine(content); ok {
		real, exists, err := p.place(permission.GitPath(gitdir, common), "the commondir file of "+gitdir)
		if err != nil {
			return err
		}
		if exists {
			files = append(files, filepath.Join(real, "config"))
		}
	}
	for _, f := range files {
		if err := p.config(f, worktree, 0); err != nil {
			return err
		}
	}
	return nil
}

func (p *protector) config(file, worktree string, depth int) error {
	if depth > maxIncludeDepth || p.visited[file] {
		return nil
	}
	p.visited[file] = true
	settings, err := readGitConfig(file)
	if err != nil {
		return err
	}
	for _, s := range settings {
		base := filepath.Dir(file)
		switch s.key {
		case "core.hookspath":
			base = worktree
		case "include.path", "includeif.*.path":
		default:
			continue
		}
		path, ok, err := expandGitPath(s.value, base)
		if err != nil {
			return fmt.Errorf("%s in %s: %w", s.name, file, err)
		}
		if !ok {
			continue
		}
		real, exists, err := p.place(path, s.name+" in "+file)
		if err != nil {
			return err
		}
		if exists && s.key != "core.hookspath" {
			if err := p.config(real, worktree, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *protector) enclosing() error {
	for dir := filepath.Dir(p.root); ; dir = filepath.Dir(dir) {
		dotgit := filepath.Join(dir, ".git")
		info, err := os.Stat(dotgit)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("checking %s, which may hold the git settings of the repository the project is in: %w", dotgit, err)
		}
		if err == nil {
			switch {
			case info.IsDir():
				return p.repository(dotgit, dir)
			case info.Mode().IsRegular():
				gitdir, ok, err := p.gitdirOf(dotgit)
				if err != nil || !ok {
					return err
				}
				return p.repository(gitdir, dir)
			}
			return nil
		}
		if filepath.Dir(dir) == dir {
			return nil
		}
	}
}

func expandGitPath(v, base string) (string, bool, error) {
	switch {
	case v == "":
		return "", false, nil
	case v == "~", strings.HasPrefix(v, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false, fmt.Errorf("finding the home folder %s starts from: %w", v, err)
		}
		return home + v[1:], true, nil
	case strings.HasPrefix(v, "~"):
		name, rest, _ := strings.Cut(v[1:], "/")
		u, err := user.Lookup(name)
		if err != nil {
			return "", false, refuse("can't tell where %s points, since the home folder of user %q can't be found (%v); change the setting before you start", v, name, err)
		}
		if u.HomeDir == "" {
			return "", false, refuse("can't tell where %s points, since user %q has no home folder; change the setting before you start", v, name)
		}
		return u.HomeDir + "/" + rest, true, nil
	case strings.HasPrefix(v, "%(prefix)/"):
		return "", false, refuse("can't tell where %s points, since Zest doesn't know git's install prefix; change the setting before you start", v)
	}
	return permission.GitPath(base, v), true, nil
}

func gitFile(file string) (_ string, _ bool, err error) {
	f, info, err := openNow(file)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reading %s: %w", file, err)
	}
	defer closeRead(f, &err)
	content, err := io.ReadAll(io.LimitReader(f, permission.GitFileLimit+1))
	if err != nil {
		return "", false, fmt.Errorf("reading %s: %w", file, err)
	}
	if err := permission.CheckGitFile(info.Mode().IsRegular(), int64(len(content))); err != nil {
		return "", false, refuse("%s %s", file, err)
	}
	return string(content), true, nil
}

func openNow(file string) (*os.File, fs.FileInfo, error) {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, nil, errors.Join(err, f.Close())
	}
	return f, info, nil
}

func closeRead(f *os.File, err *error) {
	if cerr := f.Close(); cerr != nil {
		*err = errors.Join(*err, fmt.Errorf("closing %s: %w", f.Name(), cerr))
	}
}

type gitSetting struct {
	key   string
	name  string
	value string
}

func readGitConfig(file string) (_ []gitSetting, err error) {
	f, info, err := openNow(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the git settings in %s: %w", file, err)
	}
	defer closeRead(f, &err)
	if info.Mode()&fs.ModeNamedPipe != 0 {
		return nil, refuse("%s, which holds git settings, is a pipe, so Zest can't tell what it says; replace it with a file before you start", file)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxGitConfigBytes))
	if err != nil {
		return nil, fmt.Errorf("reading the git settings in %s: %w", file, err)
	}
	var settings []gitSetting
	section, display := "", ""
	for _, line := range configLines(string(data)) {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			end := headerEnd(t)
			if end < 0 {
				continue
			}
			section, display = sectionName(t[1:end])
			t = strings.TrimSpace(t[end+1:])
		}
		if t == "" || t[0] == '#' || t[0] == ';' {
			continue
		}
		name, value, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		settings = append(settings, gitSetting{
			key:   section + "." + strings.ToLower(name),
			name:  display + "." + name,
			value: configValue(value),
		})
	}
	return settings, nil
}

func configLines(data string) []string {
	var lines []string
	var current strings.Builder
	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimSuffix(line, "\r")
		trailing := len(line) - len(strings.TrimRight(line, `\`))
		if trailing%2 == 1 {
			current.WriteString(line[:len(line)-1])
			continue
		}
		current.WriteString(line)
		lines = append(lines, current.String())
		current.Reset()
	}
	if current.Len() > 0 {
		lines = append(lines, current.String())
	}
	return lines
}

func headerEnd(t string) int {
	quoted := false
	for i := 1; i < len(t); i++ {
		switch {
		case quoted && t[i] == '\\':
			i++
		case t[i] == '"':
			quoted = !quoted
		case !quoted && t[i] == ']':
			return i
		}
	}
	return -1
}

func sectionName(header string) (string, string) {
	header = strings.TrimSpace(header)
	end := strings.IndexAny(header, " \t\".")
	if end < 0 {
		return strings.ToLower(header), header
	}
	return strings.ToLower(header[:end]) + ".*", header[:end]
}

func configValue(raw string) string {
	var b strings.Builder
	quoted := false
	pending := ""
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == '"':
			quoted = !quoted
			b.WriteString(pending)
			pending = ""
		case c == '\\' && i+1 < len(raw):
			i++
			b.WriteString(pending)
			pending = ""
			switch raw[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			default:
				b.WriteByte(raw[i])
			}
		case !quoted && (c == '#' || c == ';'):
			return strings.TrimLeft(b.String(), " \t")
		case !quoted && (c == ' ' || c == '\t'):
			pending += string(c)
		default:
			b.WriteString(pending)
			pending = ""
			b.WriteByte(c)
		}
	}
	return strings.TrimLeft(b.String(), " \t")
}

func mountParents(root string, protected []string) []string {
	seen := map[string]bool{}
	for _, p := range protected {
		for dir := filepath.Dir(p); dir != root && contain.Within(root, dir); dir = filepath.Dir(dir) {
			if !insideAny(dir, protected) {
				seen[dir] = true
			}
		}
	}
	return byDepth(slices.Collect(maps.Keys(seen)))
}

func insideAny(dir string, protected []string) bool {
	return slices.ContainsFunc(protected, func(p string) bool { return contain.Within(p, dir) })
}

func byDepth(paths []string) []string {
	slices.SortFunc(paths, func(a, b string) int {
		if d := strings.Count(a, string(filepath.Separator)) - strings.Count(b, string(filepath.Separator)); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	return paths
}

func (r *Runner) recheck(callID string) error {
	r.recheckMu.Lock()
	defer r.recheckMu.Unlock()
	now, err := scanGit(r.root)
	if err != nil {
		return err
	}
	kept, changes := compareGit(r.gits, now, callID, "after this command")
	r.liveMu.Lock()
	open := len(r.live) > 0 || r.unwatched
	r.liveMu.Unlock()
	if err := saveBaseline(r.baseline, kept, open); err != nil {
		changes = append(changes, err.Error())
	}
	if len(changes) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s; look at it with ls and cat, never with git, whose settings can run programs; no more commands run in this session; if you made a moved .git yourself, rename it back to .git and start a new session", domain.ErrIsolationBroken, strings.Join(changes, "; "))
}

func quarantine(path, callID string) (string, error) {
	dest := filepath.Join(filepath.Dir(path), QuarantinePrefix+safeID(callID))
	if _, err := os.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
		dest += "-" + randomHex()
	}
	if err := os.Rename(path, dest); err != nil {
		return "", err
	}
	return dest, nil
}
