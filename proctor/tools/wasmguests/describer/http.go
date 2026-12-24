//go:build wasip1 && zesthttp

package main

import "unsafe"

//go:wasmimport zest http
func zestHTTP(ptr unsafe.Pointer, n uint32) uint32

//go:wasmimport zest http
func zestHTTPAt(address, n uint32) uint32

func init() {
	doorFuncs["http"] = zestHTTP
	misuses["http-outside"] = func() { zestHTTPAt(outsideMemory, 16) }
}
