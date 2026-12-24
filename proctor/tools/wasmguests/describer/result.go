//go:build wasip1 && (zestexec || zesthttp || zestnet || zestmodel || zestuser)

package main

import "unsafe"

//go:wasmimport zest result
func zestResult(ptr unsafe.Pointer, n uint32) uint32

func init() {
	doorResult = func(n uint32) []byte {
		buf := make([]byte, n)
		zestResult(unsafe.Pointer(&buf[0]), n)
		return buf
	}
}
