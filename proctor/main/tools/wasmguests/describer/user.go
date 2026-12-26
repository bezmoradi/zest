//go:build wasip1 && zestuser

package main

import "unsafe"

//go:wasmimport zest user
func zestUser(ptr unsafe.Pointer, n uint32) uint32

func init() {
	doorFuncs["user"] = zestUser
}
