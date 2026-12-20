//go:build wasip1 && zesthttp

package main

import "unsafe"

//go:wasmimport zest http
func zestHTTP(ptr unsafe.Pointer, n uint32) uint32

func init() {
	doorFuncs["http"] = zestHTTP
}
