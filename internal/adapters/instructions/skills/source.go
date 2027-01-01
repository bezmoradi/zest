package skills

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/bezmoradi/zest/internal/core/instructions/domain"
	"github.com/bezmoradi/zest/internal/core/instructions/ports"
)

type Keys interface {
	Longest() int
	Before(data []byte, limit int) int
}

type Source struct {
	keys Keys
}

var (
	_ ports.SkillSource = Source{}
	_ ports.AgentSource = Source{}
)

var errChanged = errors.New("it changed while it was read")

func New(keys Keys) Source {
	return Source{keys: keys}
}

func skipped(name string) bool {
	return name == ".git" || name == "node_modules"
}

type scan struct {
	ctx     context.Context
	within  string
	visited map[string]bool
	folders int
	out     domain.SkillScan
}

func (Source) SameFolder(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return a == b
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

func (Source) Scan(ctx context.Context, dir, confineTo string) (domain.SkillScan, error) {
	s, real, err := begin(ctx, dir, confineTo)
	if err != nil || real == "" {
		return s.out, err
	}
	if err := s.walk(dir, real, 1); err != nil {
		return domain.SkillScan{}, err
	}
	return s.out, nil
}

func (Source) ScanAgents(ctx context.Context, dir, confineTo string) (domain.AgentScan, error) {
	s, real, err := begin(ctx, dir, confineTo)
	if err != nil || real == "" {
		return domain.AgentScan{Skipped: s.out.Skipped}, err
	}
	entries, err := os.ReadDir(real)
	if err != nil {
		return domain.AgentScan{}, err
	}
	var out domain.AgentScan
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return domain.AgentScan{}, err
		}
		if strings.HasPrefix(e.Name(), ".") || !strings.HasSuffix(e.Name(), domain.AgentFileEnd) {
			continue
		}
		if len(out.Files) == domain.MaxAgents {
			out.Stopped = true
			break
		}
		found := filepath.Join(dir, e.Name())
		if file, ok := s.target(found, filepath.Join(real, e.Name()), e, fs.FileMode.IsRegular); ok {
			out.Files = append(out.Files, domain.AgentFile{Found: found, Real: file})
		}
	}
	out.Skipped = s.out.Skipped
	return out, nil
}

func begin(ctx context.Context, dir, confineTo string) (*scan, string, error) {
	s := &scan{ctx: ctx}
	real, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return s, "", nil
	}
	if err != nil {
		return s, "", err
	}
	s.visited = map[string]bool{real: true}
	if confineTo == "" {
		return s, real, nil
	}
	if s.within, err = filepath.EvalSymlinks(confineTo); err != nil {
		return s, "", err
	}
	if !domain.Inside(real, s.within) {
		s.out.Skipped = []domain.SkippedFolder{{Path: dir, Err: domain.ErrOutsideProject}}
		return s, "", nil
	}
	return s, real, nil
}

func (s *scan) walk(shown, real string, depth int) error {
	entries, err := os.ReadDir(real)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		if s.folders >= domain.MaxScanFolders || len(s.out.Folders) >= domain.MaxSkills {
			s.out.Stopped = true
			return nil
		}
		if skipped(e.Name()) {
			continue
		}
		found := filepath.Join(shown, e.Name())
		folder, ok := s.target(found, filepath.Join(real, e.Name()), e, fs.FileMode.IsDir)
		if !ok || s.visited[folder] {
			continue
		}
		s.visited[folder] = true
		s.folders++
		name, err := skillFile(folder)
		if err != nil {
			s.out.Skipped = append(s.out.Skipped, domain.SkippedFolder{Path: found, Err: err})
			continue
		}
		if name == domain.SkillFileName {
			s.out.Folders = append(s.out.Folders, domain.SkillFolder{Found: found, Real: folder})
			continue
		}
		if name != "" {
			s.out.Skipped = append(s.out.Skipped, domain.SkippedFolder{Path: found, Err: fmt.Errorf("its file is named %s, and Zest reads only a file named exactly %s; rename it", name, domain.SkillFileName)})
			continue
		}
		if depth < domain.MaxScanDepth {
			if err := s.walk(found, folder, depth+1); err != nil {
				s.out.Skipped = append(s.out.Skipped, domain.SkippedFolder{Path: found, Err: err})
			}
		}
	}
	return nil
}

func skillFile(folder string) (string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return "", domain.PlainReadError(err)
	}
	other := ""
	for _, e := range entries {
		switch {
		case e.Name() == domain.SkillFileName:
			return e.Name(), nil
		case strings.EqualFold(e.Name(), domain.SkillFileName):
			other = e.Name()
		}
	}
	return other, nil
}

func (s *scan) target(found, full string, e fs.DirEntry, wanted func(fs.FileMode) bool) (string, bool) {
	if e.Type()&fs.ModeSymlink == 0 {
		return full, wanted(e.Type())
	}
	target, err := filepath.EvalSymlinks(full)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = domain.ErrDangling
		}
		s.out.Skipped = append(s.out.Skipped, domain.SkippedFolder{Path: found, Err: err})
		return "", false
	}
	info, err := os.Stat(target)
	if err != nil || !wanted(info.Mode()) {
		return "", false
	}
	if s.within != "" && !domain.Inside(target, s.within) {
		s.out.Skipped = append(s.out.Skipped, domain.SkippedFolder{Path: found, Err: domain.ErrOutsideProject})
		return "", false
	}
	if s.within != "" {
		if root, err := os.Stat(s.within); err == nil && os.SameFile(root, info) {
			s.out.Skipped = append(s.out.Skipped, domain.SkippedFolder{Path: found, Err: domain.ErrProjectRoot})
			return "", false
		}
	}
	return target, true
}

func (s Source) Read(_ context.Context, folder, file string, limit int) (_ domain.Content, err error) {
	full := filepath.Join(folder, filepath.FromSlash(file))
	target, err := filepath.EvalSymlinks(full)
	if errors.Is(err, fs.ErrNotExist) {
		if _, lerr := os.Lstat(full); lerr == nil {
			return domain.Content{}, domain.ErrDangling
		}
		return domain.Content{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Content{}, err
	}
	if !domain.Inside(target, folder) {
		return domain.Content{}, domain.ErrOutsideSkill
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return domain.Content{}, err
	}
	defer closeChecked(root, folder, &err)
	f, err := root.OpenFile(filepath.FromSlash(file), os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if err != nil {
		return domain.Content{}, domain.PlainReadError(err)
	}
	defer closeChecked(f, file, &err)
	st, err := f.Stat()
	if err != nil {
		return domain.Content{}, err
	}
	if !st.Mode().IsRegular() {
		return domain.Content{}, domain.ErrNotRegular
	}
	if now, err := os.Stat(target); err != nil || !os.SameFile(now, st) {
		return domain.Content{}, errChanged
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit+s.keys.Longest())))
	if err != nil {
		return domain.Content{}, err
	}
	if len(data) > limit {
		return domain.Content{Data: data[:s.keys.Before(data, limit)], Truncated: true, Real: target}, nil
	}
	return domain.Content{Data: data, Real: target}, nil
}

func (Source) Files(ctx context.Context, folder string) (_ domain.FileList, err error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return domain.FileList{}, err
	}
	defer closeChecked(root, folder, &err)
	var out domain.FileList
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if p == "." {
			return nil
		}
		if d.IsDir() {
			if skipped(d.Name()) || strings.Count(p, "/")+1 >= domain.MaxScanDepth {
				return fs.SkipDir
			}
			return nil
		}
		if p == domain.SkillFileName {
			return nil
		}
		if len(out.Files) == domain.MaxListedFiles {
			out.More = true
			return fs.SkipAll
		}
		out.Files = append(out.Files, p)
		return nil
	})
	if err != nil {
		return domain.FileList{}, err
	}
	return out, nil
}

func closeChecked(c io.Closer, what string, err *error) {
	if cerr := c.Close(); cerr != nil {
		*err = errors.Join(*err, fmt.Errorf("closing %s: %w", what, cerr))
	}
}
