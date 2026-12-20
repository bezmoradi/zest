package wazero

import "golang.org/x/sys/unix"

func hiddenFileSystem(fd int) (bool, error) {
	var fs unix.Statfs_t
	if err := unix.Fstatfs(fd, &fs); err != nil {
		return false, err
	}
	switch int64(fs.Type) {
	case unix.PROC_SUPER_MAGIC, unix.SYSFS_MAGIC:
		return true, nil
	}
	return false, nil
}

const utimeOmit = (1 << 30) - 2
