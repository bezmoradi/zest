package main

import (
	"errors"
	"fmt"
	"runtime"

	"golang.org/x/sys/unix"
)

func hostArch() (string, error) {
	if runtime.GOARCH != "amd64" {
		return runtime.GOARCH, nil
	}
	translated, err := unix.SysctlUint32("sysctl.proc_translated")
	switch {
	case errors.Is(err, unix.ENOENT):
		return runtime.GOARCH, nil
	case err != nil:
		return "", fmt.Errorf("checking whether zest runs under Rosetta: %w", err)
	case translated == 1:
		return "arm64", nil
	}
	return runtime.GOARCH, nil
}
