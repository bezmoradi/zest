//go:build wasip1 && zestmodel

package main

import "unsafe"

//go:wasmimport zest model
func zestModel(ptr unsafe.Pointer, n uint32) uint32

func init() {
	doorFuncs["model"] = zestModel
}
