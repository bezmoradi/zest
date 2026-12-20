package wazero

import (
	"errors"
	"fmt"
	"path/filepath"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type isolation struct {
	frozen []string
	known  bool
}

func folderKey(f domain.GrantFolder) string { return f.Door.String() + "\x00" + f.Path }

func (s *Session) HideFolders(paths []string) error {
	return s.hidden.set(paths)
}

func (s *Session) OpenFolders(e domain.ActiveExtension, isolated bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range e.Folders {
		key := folderKey(f)
		if _, ok := s.folders[key]; ok {
			continue
		}
		real, err := filepath.EvalSymlinks(f.Path)
		if err != nil {
			return fmt.Errorf("extension %s: opening the folder of %s: %w", e.Name, f.Door, err)
		}
		fd, err := unix.Open(real, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return fmt.Errorf("extension %s: opening the folder of %s at %s: %w", e.Name, f.Door, real, err)
		}
		if _, errno := s.hidden.hidesOpen(fd); errno != 0 {
			return errors.Join(fmt.Errorf("extension %s: the folder of %s is one no extension may reach", e.Name, f.Door), unix.Close(fd))
		}
		s.folders[key] = &grantTop{path: f.Path, real: real, fd: fd, write: f.Door.Kind == permission.DoorFilesWrite}
		if isolated {
			s.isolated[key] = true
		}
	}
	return nil
}

func (s *Session) Isolate(root string, frozen []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.isolation[root] = isolation{frozen: frozen, known: true}
}

func (s *Session) grantFS(f domain.GrantFolder, door *doorCall) (*grantFS, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	top, ok := s.folders[folderKey(f)]
	if !ok {
		return nil, fmt.Errorf("the folder of its grant %s isn't open in this process", f.Door)
	}
	g := &grantFS{top: top, hidden: &s.hidden, door: door, readOnly: !top.write || door.scope.Closes(permission.DoorFilesWrite)}
	if s.isolated[folderKey(f)] {
		iso := s.isolation[door.scope.Root]
		g.frozen = iso.frozen
		if !iso.known {
			g.readOnly = true
		}
	}
	return g, nil
}
