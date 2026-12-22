package read

import (
	"errors"
	"io/fs"
	"os"
)

func readIgnore(root *os.Root, name string) ([]byte, bool) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, !errors.Is(err, fs.ErrNotExist)
	}
	if !info.Mode().IsRegular() {
		return nil, false
	}
	data, skip := load(root, name, false)
	return data, skip != notSkipped
}
