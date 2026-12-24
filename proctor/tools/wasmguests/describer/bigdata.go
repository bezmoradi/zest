//go:build wasip1 && bigdata

package main

var initialMemory [32 << 20]byte

func init() {
	hook = func() {
		initialMemory[len(initialMemory)-1] = 1
	}
}
