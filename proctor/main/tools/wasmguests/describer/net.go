//go:build wasip1 && zestnet

package main

import "unsafe"

//go:wasmimport zest net
func zestNet(ptr unsafe.Pointer, n uint32) uint32

func init() {
	doorFuncs["net"] = zestNet
}
