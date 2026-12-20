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
	isolated bool
	frozen   []string
	known    bool
}

func folderKey(f domain.GrantFolder) string { return f.Door.String() + "\x00" + f.Path }

func (s *Session) HideFolders(paths []string) error {
	return s.hidden.set(paths)
}

func (s *Session) OpenFolders(e domain.ActiveExtension, root string, isolated bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	iso := s.isolation[root]
	iso.isolated = isolated
	s.isolation[root] = iso
	for _, f := range e.Folders {
		real, err := filepath.EvalSymlinks(f.Path)
		if err != nil {
			return fmt.Errorf("opening the folder of %s: %w", f.Door, err)
		}
		if top, ok := s.folders[folderKey(f)]; ok {
			if err := s.reuse(top, f, real); err != nil {
				return err
			}
			continue
		}
		fd, err := unix.Open(real, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return fmt.Errorf("opening the folder of %s at %s: %w", f.Door, real, err)
		}
		if _, errno := s.hidden.hidesOpen(fd); errno != 0 {
			return errors.Join(fmt.Errorf("the folder of %s is one no extension may reach", f.Door), unix.Close(fd))
		}
		own := f.Door.Kind == permission.DoorState
		top := &grantTop{path: f.Path, real: real, fd: fd, write: own || f.Door.Kind == permission.DoorFilesWrite, own: own}
		if own {
			top.state = &stateCount{folder: f.Path}
		}
		s.folders[folderKey(f)] = top
	}
	return nil
}

func (s *Session) reuse(top *grantTop, f domain.GrantFolder, real string) error {
	if real != top.real {
		return fmt.Errorf("the folder of %s now leads to %s, not to %s, which this process opened first; restart Zest to reach it", f.Door, real, top.real)
	}
	var now, opened unix.Stat_t
	if err := unix.Stat(real, &now); err != nil {
		return fmt.Errorf("checking the folder of %s at %s: %w", f.Door, real, err)
	}
	if err := unix.Fstat(top.fd, &opened); err != nil {
		return fmt.Errorf("checking the folder of %s this process opened at %s: %w", f.Door, top.real, err)
	}
	if now.Dev != opened.Dev || now.Ino != opened.Ino {
		return fmt.Errorf("the folder of %s at %s was replaced since this process opened it first; restart Zest to reach it", f.Door, real)
	}
	if _, errno := s.hidden.hidesOpen(top.fd); errno != 0 {
		return fmt.Errorf("the folder of %s is one no extension may reach", f.Door)
	}
	return nil
}

func (s *Session) Isolate(root string, frozen []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.isolation[root] = isolation{isolated: s.isolation[root].isolated, frozen: frozen, known: true}
}

func (s *Session) grantFS(f domain.GrantFolder, door *doorCall) (*grantFS, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	top, ok := s.folders[folderKey(f)]
	if !ok {
		return nil, fmt.Errorf("the folder of its grant %s isn't open in this process", f.Door)
	}
	g := &grantFS{top: top, hidden: &s.hidden, door: door, readOnly: !top.write || door.scope.Closes(permission.DoorFilesWrite)}
	if top.own {
		g.readOnly = false
		return g, nil
	}
	if iso := s.isolation[door.scope.Root]; iso.isolated {
		g.frozen = iso.frozen
		if !iso.known {
			g.readOnly = true
		}
	}
	return g, nil
}
