package jsonl

import (
	"strings"

	"golang.org/x/sys/unix"
)

var networkFilesystems = map[string]bool{"nfs": true, "smbfs": true, "afpfs": true, "webdav": true, "cifs": true, "macfuse": true, "osxfuse": true, "fusefs": true}

func networkFilesystem(path string) (string, bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return "", false
	}
	name := unix.ByteSliceToString(st.Fstypename[:])
	return name, networkFilesystems[strings.ToLower(name)]
}
