package wazero

import "golang.org/x/sys/unix"

const devFileSystem = "devfs"

func hiddenFileSystem(fd int) (bool, error) {
	var fs unix.Statfs_t
	if err := unix.Fstatfs(fd, &fs); err != nil {
		return false, err
	}
	return unix.ByteSliceToString(fs.Fstypename[:]) == devFileSystem, nil
}

const utimeOmit = -2
