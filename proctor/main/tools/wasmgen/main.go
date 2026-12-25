package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	mib          = 1 << 20
	answer       = `{"abi":1,"describe":{"built_revision":0,"min_revision":0,"resources":{"memory_mib":64,"timeout_seconds":30,"max_input_bytes":1048576},"kinds":{"command_check":{}},"doors":[%s]}}`
	answerOffset = 16
	allOnes      = 0xffffffff
	filePerm     = 0o600
	densePattern = "\x41\x00\x04\x40\x0b"
	opNop        = 0x01
	opEnd        = 0x0b
	opTrap       = 0x00
	opCall       = 0x10
	valueI32     = 0x7f
	wideArity    = 1_000
	wideType     = 3
	firstExtra   = 2
)

type imp struct{ module, name string }

type module struct {
	types        int
	imports      []imp
	extraFuncs   int
	tableMin     uint32
	tables       int
	globals      int
	extraExports int
	elemSegs     int
	elemEntries  int
	dataSegs     int
	locals       []uint32
	bodyNops     int
	denseCode    int
	wideBodies   int
	leftOnStack  bool
	trapsAtStart bool
	cutTo        int
	doors        []string
	pages        uint32
	markers      []string
	reactor      bool
	hugeTypes    bool
	nameFuncs    bool
	nameLocals   bool
	padTo        int
	trailing     []byte
}

func base() module {
	return module{types: 3, tables: 1, tableMin: 1, pages: 1, markers: []string{"zest_abi_1"}}
}

func uleb(v uint64) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			out = append(out, b|0x80)
			continue
		}
		return append(out, b)
	}
}

func name(s string) []byte { return append(uleb(uint64(len(s))), s...) }

func section(id byte, body []byte) []byte {
	return append(append([]byte{id}, uleb(uint64(len(body)))...), body...)
}

func vector(n int, item func(i int) []byte) []byte {
	out := uleb(uint64(n))
	for i := range n {
		out = append(out, item(i)...)
	}
	return out
}

func funcBody(locals []byte, code []byte) []byte {
	body := append(locals, code...)
	return append(uleb(uint64(len(body))), body...)
}

func (m module) build() []byte {
	var b bytes.Buffer
	b.Write([]byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00})
	types := []byte{0x60, 0x00, 0x00}
	fdWrite := []byte{0x60, 0x04, valueI32, valueI32, valueI32, valueI32, 0x01, valueI32}
	host := []byte{0x60, 0x02, valueI32, valueI32, 0x01, valueI32}
	if m.hugeTypes {
		b.Write(section(1, append(uleb(allOnes), types...)))
	} else {
		b.Write(section(1, vector(m.types, func(i int) []byte {
			switch i {
			case 1:
				return fdWrite
			case 2:
				return host
			case wideType:
				if m.wideBodies > 0 {
					values := vector(wideArity, func(int) []byte { return []byte{valueI32} })
					return slices([]byte{0x60}, values, values)
				}
			}
			return types
		})))
	}
	imports := append([]imp{{"wasi_snapshot_preview1", "fd_write"}}, m.imports...)
	b.Write(section(2, vector(len(imports), func(i int) []byte {
		t := byte(1)
		if imports[i].module != "wasi_snapshot_preview1" {
			t = 2
		}
		return slices(name(imports[i].module), name(imports[i].name), []byte{0x00, t})
	})))
	bodies := m.bodies()
	b.Write(section(3, vector(len(bodies), func(i int) []byte {
		if m.wideBodies > 0 && i == firstExtra {
			return []byte{wideType}
		}
		return []byte{0x00}
	})))
	if m.tables > 0 {
		b.Write(section(4, vector(m.tables, func(int) []byte { return slices([]byte{0x70, 0x00}, uleb(uint64(m.tableMin))) })))
	}
	b.Write(section(5, vector(1, func(int) []byte { return slices([]byte{0x00}, uleb(uint64(m.pages))) })))
	if m.globals > 0 {
		b.Write(section(6, vector(m.globals, func(int) []byte { return []byte{valueI32, 0x00, 0x41, 0x00, opEnd} })))
	}
	start := uint64(len(imports))
	exports := [][]byte{slices(name("memory"), []byte{0x02, 0x00})}
	entry := "_start"
	if m.reactor {
		entry = "_initialize"
	}
	exports = append(exports, slices(name(entry), []byte{0x00}, uleb(start)))
	for _, marker := range m.markers {
		exports = append(exports, slices(name(marker), []byte{0x00}, uleb(start+1)))
	}
	for i := range m.extraExports {
		exports = append(exports, slices(name(fmt.Sprintf("e%d", i)), []byte{0x00}, uleb(start)))
	}
	b.Write(section(7, vector(len(exports), func(i int) []byte { return exports[i] })))
	if m.elemSegs > 0 {
		b.Write(section(9, vector(m.elemSegs, func(int) []byte {
			return slices([]byte{0x01, 0x00}, vector(m.elemEntries, func(int) []byte { return uleb(start) }))
		})))
	}
	b.Write(section(10, vector(len(bodies), func(i int) []byte { return bodies[i] })))
	quoted := make([]string, len(m.doors))
	for i, door := range m.doors {
		quoted[i] = strconv.Quote(door)
	}
	described := fmt.Sprintf(answer, strings.Join(quoted, ","))
	data := make([]byte, answerOffset)
	copy(data, slices(le32(answerOffset), le32(uint32(len(described)))))
	data = append(data, described...)
	b.Write(section(11, vector(1+m.dataSegs, func(i int) []byte {
		if i == 0 {
			return slices([]byte{0x00, 0x41, 0x00, opEnd}, uleb(uint64(len(data))), data)
		}
		return []byte{0x01, 0x00}
	})))
	if m.nameFuncs {
		b.Write(section(0, slices(name("name"), []byte{0x01}, uleb(5), uleb(allOnes))))
	}
	if m.nameLocals {
		b.Write(section(0, slices(name("name"), []byte{0x02}, uleb(5), uleb(allOnes))))
	}
	if pad := m.padTo - b.Len(); pad > 0 {
		label := name("pad")
		size := pad - 2
		for 1+len(uleb(uint64(size)))+size != pad {
			size--
		}
		b.Write(section(0, append(label, make([]byte, size-len(label))...)))
	}
	b.Write(m.trailing)
	if m.cutTo > 0 {
		b.Truncate(m.cutTo)
	}
	return b.Bytes()
}

func (m module) bodies() [][]byte {
	call := []byte{0x41, 0x01, 0x41, 0x00, 0x41, 0x01, 0x41, 0x08, 0x10, 0x00, 0x1a, opEnd}
	if m.trapsAtStart {
		call = []byte{opTrap, opEnd}
	}
	bodies := [][]byte{funcBody([]byte{0x00}, call), funcBody([]byte{0x00}, []byte{opEnd})}
	if m.wideBodies > 0 {
		bodies = append(bodies, funcBody([]byte{0x00}, []byte{opTrap, opEnd}))
		for range m.wideBodies {
			bodies = append(bodies, m.wideBody(uint64(1+len(m.imports)+firstExtra)))
		}
	}
	for _, n := range m.locals {
		bodies = append(bodies, funcBody(slices([]byte{0x01}, uleb(uint64(n)), []byte{valueI32}), []byte{opEnd}))
	}
	if m.bodyNops > 0 {
		bodies = append(bodies, rawBody(m.bodyNops))
	}
	for range m.extraFuncs {
		bodies = append(bodies, funcBody([]byte{0x00}, []byte{opEnd}))
	}
	if m.denseCode > 0 {
		bodies = fillCode(bodies, m.denseCode)
	}
	return bodies
}

func codeLength(bodies [][]byte) int {
	n := len(uleb(uint64(len(bodies))))
	for _, b := range bodies {
		n += len(b)
	}
	return n
}

func fillCode(bodies [][]byte, want int) [][]byte {
	for codeLength(bodies)+mib+4 <= want {
		bodies = append(bodies, denseBody(mib))
	}
	bodies = append(bodies, denseBody(1))
	last := len(bodies) - 1
	for inner := 1; codeLength(bodies) != want; {
		inner += want - codeLength(bodies)
		bodies[last] = denseBody(inner)
	}
	return bodies
}

func (m module) wideBody(callee uint64) []byte {
	call := append([]byte{opCall}, uleb(callee)...)
	if m.leftOnStack {
		return funcBody([]byte{0x00}, slices([]byte{opTrap}, call, []byte{opEnd}))
	}
	calls := bytes.Repeat(call, (mib-4)/len(call))
	return funcBody([]byte{0x00}, slices([]byte{opTrap}, calls, []byte{opTrap, opEnd}))
}

func rawBody(size int) []byte {
	code := bytes.Repeat([]byte{opNop}, size-2)
	return funcBody([]byte{0x00}, append(code, opEnd))
}

func denseBody(size int) []byte {
	code := []byte{0x00}
	for len(code)+len(densePattern)+1 <= size {
		code = append(code, densePattern...)
	}
	for len(code)+1 < size {
		code = append(code, opNop)
	}
	code = append(code, opEnd)
	return append(uleb(uint64(len(code))), code...)
}

func le32(v uint32) []byte { return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)} }

func slices(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

var declaring = map[string][]string{
	"key":       {"env:ANTHROPIC_API_KEY"},
	"other-key": {"env:OPENAI_API_KEY"},
	"zest":      {"env:ZEST_HOME"},
	"otel":      {"env:OTEL_EXPORTER_OTLP_TRACES_HEADERS"},
	"proc":      {"files.read:/proc"},
	"sys":       {"files.read:/sys/kernel"},
	"in-state":  {"state", "files.read:{project}", "files.read:/state"},
	"home":      {"files.read:~"},
}

func variants() map[string]module {
	v := map[string]module{}
	set := func(n string, change func(*module)) {
		m := base()
		change(&m)
		v[n] = m
	}
	set("ok", func(*module) {})
	set("no-marker", func(m *module) { m.markers = nil })
	set("abi2", func(m *module) { m.markers = []string{"zest_abi_2"} })
	set("abi0", func(m *module) { m.markers = []string{"zest_abi_0"} })
	set("two-markers", func(m *module) { m.markers = []string{"zest_abi_1", "zest_abi_2"} })
	set("reactor", func(m *module) { m.reactor = true })
	set("import-env", func(m *module) { m.imports = []imp{{"env", "zest_exec"}} })
	set("browser", func(m *module) { m.imports = []imp{{"gojs", "runtime.wasmExit"}} })
	set("import-nope", func(m *module) { m.imports = []imp{{"zest", "nope"}} })
	set("locals-30m", func(m *module) { m.locals = []uint32{30_000_000} })
	set("locals-2001", func(m *module) { m.locals = []uint32{2001} })
	set("locals-total", func(m *module) {
		m.locals = make([]uint32, 501)
		for i := range m.locals {
			m.locals[i] = 1997
		}
	})
	set("table-100001", func(m *module) { m.tableMin = 100_001 })
	set("huge-vector", func(m *module) { m.hugeTypes = true })
	set("name-funcs", func(m *module) { m.nameFuncs = true })
	set("name-locals", func(m *module) { m.nameLocals = true })
	set("funcs-100001", func(m *module) { m.extraFuncs = 100_001 - 3 })
	set("types-10001", func(m *module) { m.types = 10_001 })
	set("globals-10001", func(m *module) { m.globals = 10_001 })
	set("exports-10001", func(m *module) { m.extraExports = 10_001 - 3 })
	set("imports-1001", func(m *module) {
		for range 1000 {
			m.imports = append(m.imports, imp{"wasi_snapshot_preview1", "fd_write"})
		}
	})
	set("data-100001", func(m *module) { m.dataSegs = 100_000 })
	set("elems-10001", func(m *module) { m.elemSegs, m.elemEntries = 10_001, 1 })
	set("entries-100001", func(m *module) { m.elemSegs, m.elemEntries = 1, 100_001 })
	set("body-1mib-1", func(m *module) { m.bodyNops = mib + 1 })
	set("file-16mib-1", func(m *module) { m.padTo = 16*mib + 1 })
	set("code-8mib-1", func(m *module) { m.denseCode = 8*mib + 1 })
	set("pages-8193", func(m *module) { m.pages = 8193 })
	set("every-cap", func(m *module) {
		m.types, m.extraFuncs, m.tableMin, m.globals, m.extraExports = 10_000, 100_000-3, 100_000, 10_000, 10_000-3
		m.elemSegs, m.elemEntries, m.dataSegs = 10_000, 10, 100_000-1
	})
	set("code-8mib", func(m *module) { m.denseCode = 8 * mib })
	set("slow-compile", func(m *module) { m.types, m.wideBodies = wideType+1, 7 })
	set("invalid-code", func(m *module) { m.types, m.wideBodies, m.leftOnStack = wideType+1, 1, true })
	set("traps", func(m *module) { m.trapsAtStart = true })
	set("cut-section", func(m *module) { m.cutTo = 100 })
	set("cut-header", func(m *module) { m.cutTo = 6 })
	set("trailing-byte", func(m *module) { m.trailing = []byte{0x00} })
	for n, doors := range declaring {
		set("declares-"+n, func(m *module) { m.doors = doors })
	}
	return v
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: zest-wasmgen <folder>")
		os.Exit(2)
	}
	for n, m := range variants() {
		if err := os.WriteFile(filepath.Join(os.Args[1], n+".wasm"), m.build(), filePerm); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
