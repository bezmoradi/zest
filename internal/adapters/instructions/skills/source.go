package skills

import (
	"bytes"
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

type Source struct {
	secrets []string
}

var _ ports.SkillSource = Source{}

var errChanged = errors.New("it changed while it was read")

func New(secrets []string) Source {
	return Source{secrets: secrets}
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

func (Source) Scan(ctx context.Context, dir, confineTo string) (domain.SkillScan, error) {
	real, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return domain.SkillScan{}, nil
	}
	if err != nil {
		return domain.SkillScan{}, err
	}
	s := &scan{ctx: ctx, visited: map[string]bool{real: true}}
	if confineTo != "" {
		within, err := filepath.EvalSymlinks(confineTo)
		if err != nil {
			return domain.SkillScan{}, err
		}
		if !domain.Inside(real, within) {
			return domain.SkillScan{Skipped: []domain.SkippedFolder{{Path: dir, Err: domain.ErrOutsideProject}}}, nil
		}
		s.within = within
	}
	if err := s.walk(dir, real, 1); err != nil {
		return domain.SkillScan{}, err
	}
	return s.out, nil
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
		folder, ok := s.folder(found, filepath.Join(real, e.Name()), e)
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

func (s *scan) folder(found, full string, e fs.DirEntry) (string, bool) {
	if e.Type()&fs.ModeSymlink == 0 {
		return full, e.IsDir()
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
	if err != nil || !info.IsDir() {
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
	longest := 1
	for _, secret := range s.secrets {
		longest = max(longest, len(secret))
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit+longest)))
	if err != nil {
		return domain.Content{}, err
	}
	if len(data) > limit {
		return domain.Content{Data: data[:s.cutBeforeSecret(data, limit)], Truncated: true, Real: target}, nil
	}
	return domain.Content{Data: data, Real: target}, nil
}

func (s Source) cutBeforeSecret(data []byte, limit int) int {
	cut := limit
	for _, secret := range s.secrets {
		from := max(limit-len(secret)+1, 0)
		if at := bytes.Index(data[from:], []byte(secret)); at >= 0 {
			cut = min(cut, from+at)
		}
	}
	return cut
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
