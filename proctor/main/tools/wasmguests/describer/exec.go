//go:build wasip1 && zestexec

package main

import "unsafe"

//go:wasmimport zest exec
func zestExec(ptr unsafe.Pointer, n uint32) uint32

//go:wasmimport zest exec
func zestExecAt(address, n uint32) uint32

func init() {
	doorFuncs["exec"] = zestExec
	misuses["exec-outside"] = func() { zestExecAt(outsideMemory, 16) }
	hook = func() {
		if variant == "call-exec" {
			req := []byte(`{}`)
			zestExec(unsafe.Pointer(&req[0]), uint32(len(req)))
		}
	}
}
