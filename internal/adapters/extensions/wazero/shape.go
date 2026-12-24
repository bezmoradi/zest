package wazero

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	wasiModule   = "wasi_snapshot_preview1"
	hostModule   = "zest"
	markerPrefix = "zest_abi_"
	startExport  = "_start"
	reactorInit  = "_initialize"
	memoryExport = "memory"
	hostResult   = "result"
)

var hostDoors = map[string][]permission.DoorKind{
	"http":  {permission.DoorHTTP},
	"net":   {permission.DoorNetConnect, permission.DoorNetListen},
	"exec":  {permission.DoorExec},
	"model": {permission.DoorModel},
	"user":  {permission.DoorUser},
}

var hostSignature = funcType{params: []byte{valueI32, valueI32}, results: []byte{valueI32}}

func checkShape(info *moduleInfo, wasi map[string]funcType) error {
	for _, imp := range info.imports {
		t, ok := info.typeAt(imp.typeOf)
		if !ok {
			return refuse("imports %s.%s with a type the module doesn't declare", imp.module, imp.name)
		}
		switch imp.module {
		case wasiModule:
			want, known := wasi[imp.name]
			if !known {
				return refuse("imports %s.%s, which WASI preview 1 doesn't have", imp.module, imp.name)
			}
			if !sameType(want, t) {
				return refuse("imports %s.%s with a type WASI preview 1 doesn't give it", imp.module, imp.name)
			}
		case hostModule:
			if _, known := hostDoors[imp.name]; !known && imp.name != hostResult {
				return refuse("imports zest.%s, which isn't a Zest host function: they are zest.result, zest.http, zest.net, zest.exec, zest.model and zest.user", imp.name)
			}
			if !sameType(hostSignature, t) {
				return refuse("imports zest.%s with the wrong type: every zest function is (i32, i32) -> i32", imp.name)
			}
		default:
			return refuse("imports %s.%s: a module imports only from wasi_snapshot_preview1 and zest, so build it for WASI preview 1, not for a browser or another host", imp.module, imp.name)
		}
	}
	start, hasStart := info.export(startExport, externFunc)
	_, reactor := info.export(reactorInit, externFunc)
	if reactor || !hasStart {
		return refuse("is a reactor: build it as a command module, not a reactor (it must export _start and not _initialize)")
	}
	if t, ok := info.functionType(start.index); !ok || len(t.params) != 0 || len(t.results) != 0 {
		return refuse("exports _start with a type other than () -> ()")
	}
	if info.memories != 1 {
		return refuse("defines %d memories; a module defines exactly one, exported as memory", info.memories)
	}
	var memories []string
	for _, e := range info.exports {
		if e.kind == externMemory {
			memories = append(memories, e.name)
		}
	}
	if len(memories) != 1 || memories[0] != memoryExport {
		return refuse("must export its one memory as memory, and no other")
	}
	return checkMarker(info)
}

func checkMarker(info *moduleInfo) error {
	var markers []exportEntry
	for _, e := range info.exports {
		if _, ok := markerABI(e.name); ok {
			markers = append(markers, e)
		}
	}
	switch len(markers) {
	case 0:
		return refuse("isn't a Zest extension: it exports no zest_abi_<N> function")
	case 1:
	default:
		names := make([]string, len(markers))
		for i, m := range markers {
			names[i] = m.name
		}
		return refuse("exports %s; a module exports exactly one", strings.Join(names[:len(names)-1], ", ")+" and "+names[len(names)-1])
	}
	marker := markers[0]
	abi, _ := markerABI(marker.name)
	t, ok := info.functionType(marker.index)
	if marker.kind != externFunc || !ok || len(t.params) != 0 || len(t.results) != 0 {
		return refuse("exports %s, which must be a function of type () -> ()", marker.name)
	}
	switch {
	case abi < domain.ExtensionABI:
		return refuse("is built for Zest extension ABI %d; this Zest needs ABI %d. Rebuild it for ABI %d: see docs/reference/extensions.md and the Breaking section of the CHANGELOG", abi, domain.ExtensionABI, domain.ExtensionABI)
	case abi > domain.ExtensionABI:
		return refuse("is built for Zest extension ABI %d; this Zest supports ABI %d. Upgrade Zest, or use a build of the extension for ABI %d", abi, domain.ExtensionABI, domain.ExtensionABI)
	}
	return nil
}

func markerABI(name string) (int, bool) {
	digits, ok := strings.CutPrefix(name, markerPrefix)
	if !ok || digits == "" || (len(digits) > 1 && digits[0] == '0') {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	if err != nil || strconv.Itoa(n) != digits {
		return 0, false
	}
	return n, true
}

func (m *moduleInfo) typeAt(index uint32) (funcType, bool) {
	if index >= uint32(len(m.types)) {
		return funcType{}, false
	}
	return m.types[index], true
}

func (m *moduleInfo) export(name string, kind byte) (exportEntry, bool) {
	i := slices.IndexFunc(m.exports, func(e exportEntry) bool { return e.name == name && e.kind == kind })
	if i < 0 {
		return exportEntry{}, false
	}
	return m.exports[i], true
}

func (m *moduleInfo) hostImports() []string {
	var names []string
	for _, imp := range m.imports {
		if imp.module == hostModule && !slices.Contains(names, imp.name) {
			names = append(names, imp.name)
		}
	}
	return names
}

func sameType(a, b funcType) bool {
	return bytes.Equal(a.params, b.params) && bytes.Equal(a.results, b.results)
}

func undeclaredImport(info *moduleInfo, declared []permission.Door) error {
	for _, name := range info.hostImports() {
		kinds, needs := hostDoors[name]
		if !needs {
			continue
		}
		if !slices.ContainsFunc(declared, func(d permission.Door) bool { return slices.Contains(kinds, d.Kind) }) {
			return refuse("imports zest.%s but doesn't declare %s in describe", name, doorList(kinds))
		}
	}
	return nil
}

func doorList(kinds []permission.DoorKind) string {
	if len(kinds) == 1 {
		return fmt.Sprintf("the door %s", kinds[0])
	}
	return fmt.Sprintf("the door %s or %s", kinds[0], kinds[1])
}
