package domain

import (
	"fmt"
	"slices"
)

type GrantedFolder struct {
	Door     Door
	Path     string
	FromRoot bool
}

type HiddenFolder struct {
	Name string
	Path string
}

type GrantFault struct {
	Problem  string
	FromRoot bool
}

func (d Door) Writes() bool { return d.Kind == DoorFilesWrite || d.Kind == DoorState }

func SystemFolders() []string { return []string{"/proc", "/sys", "/dev"} }

func FolderFault(doors []Door, folders []GrantedFolder, hidden []HiddenFolder, stateFolder string, insideOnDisk func(path, folder string) bool) (GrantFault, bool) {
	lies := func(path, folder string) bool { return exactlyWithin(path, folder) || insideOnDisk(path, folder) }
	state := slices.ContainsFunc(doors, func(d Door) bool { return d.Kind == DoorState })
	for _, f := range folders {
		if i := slices.IndexFunc(hidden, func(dir HiddenFolder) bool { return within(f.Path, dir.Path) || insideOnDisk(f.Path, dir.Path) }); i >= 0 {
			return GrantFault{fmt.Sprintf("grants %s, which is or lies inside %s, a folder no extension may reach", f.Door, hidden[i].Name), f.FromRoot}, true
		}
		if state && (f.Path == "/" || exactlyWithin(f.Path, stateFolder)) {
			return GrantFault{fmt.Sprintf("grants %s with state, but its folder would collide with the state folder at %s", f.Door, stateFolder), f.FromRoot}, true
		}
	}
	for i, a := range folders {
		for _, b := range folders[i+1:] {
			if lies(a.Path, b.Path) || lies(b.Path, a.Path) {
				return GrantFault{fmt.Sprintf("grants %s and %s, which overlap: declare one (files.write also reads)", a.Door, b.Door), a.FromRoot != b.FromRoot}, true
			}
		}
	}
	return GrantFault{}, false
}
