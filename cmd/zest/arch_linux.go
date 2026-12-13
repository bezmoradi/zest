package main

import "runtime"

func hostArch() (string, error) {
	return runtime.GOARCH, nil
}
