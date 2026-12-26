//go:build wasip1 && (zestexec || zesthttp || zestnet || zestmodel || zestuser)

package main

import "unsafe"

//go:wasmimport zest result
func zestResult(ptr unsafe.Pointer, n uint32) uint32

//go:wasmimport zest result
func zestResultAt(address, n uint32) uint32

const outsideMemory = 0xfffffff0

func init() {
	doorResult = func(n uint32) []byte {
		buf := make([]byte, n)
		zestResult(unsafe.Pointer(&buf[0]), n)
		return buf
	}
	misuses["result-without-call"] = func() {
		buf := make([]byte, 64)
		zestResult(unsafe.Pointer(&buf[0]), uint32(len(buf)))
	}
	misuses["result-twice"] = func() {
		callDoor("exec", `{}`)
		misuses["result-without-call"]()
	}
	misuses["short-result"] = func() {
		request := []byte(`{}`)
		doorFuncs["exec"](unsafe.Pointer(&request[0]), uint32(len(request)))
		buf := make([]byte, 1)
		zestResult(unsafe.Pointer(&buf[0]), uint32(len(buf)))
	}
	misuses["result-outside"] = func() {
		request := []byte(`{}`)
		zestResultAt(outsideMemory, doorFuncs["exec"](unsafe.Pointer(&request[0]), uint32(len(request))))
	}
}
