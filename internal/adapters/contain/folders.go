package contain

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
)

const volumes = "/volumes"

var foldersMacOSAsksAbout = []string{
	"Desktop", "Documents", "Downloads",
	"Library/Mobile Documents", "Library/CloudStorage", "Library/Containers", "Library/Group Containers",
	"Library/Application Support/AddressBook", "Library/Calendars", "Library/Reminders",
	"Pictures/Photos Library.photoslibrary", "Music/Music",
}

func OpenFolder(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY, 0)
}

func NeverLists(err error) bool {
	return Missing(err) || errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.ENAMETOOLONG)
}

func privateFolder(homes []string, path string) string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	for _, home := range homes {
		for _, name := range foldersMacOSAsksAbout {
			if folder := filepath.Join(home, name); home != "" && WithinFold(folder, path) {
				return name
			}
		}
	}
	if below, ok := Rel(volumes, strings.ToLower(filepath.Clean(path))); ok && below != "." {
		volume, _, _ := strings.Cut(below, string(filepath.Separator))
		return filepath.Join(volumes, volume)
	}
	return ""
}

func PrivateBeside(homes, named []string, path string) bool {
	folder := privateFolder(homes, path)
	return folder != "" && !slices.ContainsFunc(named, func(known string) bool { return privateFolder(homes, known) == folder })
}
