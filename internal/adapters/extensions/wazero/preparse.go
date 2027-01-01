package wazero

import (
	"bytes"
	"errors"
	"fmt"
	"unicode/utf8"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	maxModuleBytes      = 16 << 20
	maxCodeBytes        = 8 << 20
	maxBodyBytes        = 1 << 20
	maxTypes            = 10_000
	maxTypeArity        = 1_000
	maxImports          = 1_000
	maxFunctions        = 100_000
	maxTables           = 4
	maxTableEntries     = 100_000
	maxGlobals          = 10_000
	maxExports          = 10_000
	maxElementSegments  = 10_000
	maxElementEntries   = 100_000
	maxDataSegments     = 100_000
	maxLocalsOne        = 2_000
	maxLocalsAll        = 1_000_000
	maxLocalNamesOne    = 2_000
	maxInitialPages     = 8_192
	nameSectionFunction = 1
	nameSectionLocal    = 2
)

const (
	sectionCustom byte = iota
	sectionType
	sectionImport
	sectionFunction
	sectionTable
	sectionMemory
	sectionGlobal
	sectionExport
	sectionStart
	sectionElement
	sectionCode
	sectionData
	sectionDataCount
)

const (
	externFunc byte = iota
	externTable
	externMemory
	externGlobal
)

const (
	typeFunc      = 0x60
	opEnd         = 0x0b
	refFunc       = 0x70
	refExtern     = 0x6f
	valueI32      = 0x7f
	valueI64      = 0x7e
	valueF32      = 0x7d
	valueF64      = 0x7c
	valueV128     = 0x7b
	limitsMin     = 0x00
	limitsMinMax  = 0x01
	leb128Payload = 0x7f
	leb128More    = 0x80
	maxLEB32Bytes = 5
)

var (
	wasmMagic     = []byte{0x00, 'a', 's', 'm'}
	wasmVersion1  = []byte{0x01, 0x00, 0x00, 0x00}
	componentMark = []byte{0x0d, 0x00, 0x01, 0x00}
	sectionOrder  = map[byte]int{sectionType: 1, sectionImport: 2, sectionFunction: 3, sectionTable: 4, sectionMemory: 5, sectionGlobal: 6, sectionExport: 7, sectionStart: 8, sectionElement: 9, sectionDataCount: 10, sectionCode: 11, sectionData: 12}
)

type funcType struct {
	params  []byte
	results []byte
}

type importEntry struct {
	module string
	name   string
	typeOf uint32
}

type exportEntry struct {
	name  string
	kind  byte
	index uint32
}

type moduleInfo struct {
	types         []funcType
	imports       []importEntry
	functions     []uint32
	memories      int
	initialPages  uint32
	exports       []exportEntry
	bodies        int
	functionNames uint32
}

func (m *moduleInfo) functionType(index uint32) (funcType, bool) {
	var typeIndex uint32
	imported := uint32(len(m.imports))
	switch {
	case index < imported:
		typeIndex = m.imports[index].typeOf
	case index-imported < uint32(len(m.functions)):
		typeIndex = m.functions[index-imported]
	default:
		return funcType{}, false
	}
	if typeIndex >= uint32(len(m.types)) {
		return funcType{}, false
	}
	return m.types[typeIndex], true
}

type shapeError struct {
	problem string
	cut     bool
}

func (e *shapeError) Error() string { return e.problem }

func refuse(format string, args ...any) error {
	return &shapeError{problem: fmt.Sprintf(format, args...)}
}

func cutShort(format string, args ...any) error {
	return &shapeError{problem: fmt.Sprintf(format, args...), cut: true}
}

var errTruncated = cutShort("it ends in the middle of a declaration")

type reader struct {
	data []byte
	pos  int
}

func (r *reader) left() int { return len(r.data) - r.pos }

func (r *reader) byte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, errTruncated
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *reader) u32() (uint32, error) {
	var v uint32
	for i := range maxLEB32Bytes {
		b, err := r.byte()
		if err != nil {
			return 0, err
		}
		if i == maxLEB32Bytes-1 && b > 0x0f {
			return 0, refuse("the module holds a malformed number")
		}
		v |= uint32(b&leb128Payload) << (7 * i)
		if b&leb128More == 0 {
			return v, nil
		}
	}
	return 0, refuse("the module holds a malformed number")
}

func (r *reader) skipSigned() error {
	for range 10 {
		b, err := r.byte()
		if err != nil {
			return err
		}
		if b&leb128More == 0 {
			return nil
		}
	}
	return refuse("the module holds a malformed number")
}

func (r *reader) bytes(n uint32) ([]byte, error) {
	if uint64(n) > uint64(r.left()) {
		return nil, errTruncated
	}
	b := r.data[r.pos : r.pos+int(n)]
	r.pos += int(n)
	return b, nil
}

func (r *reader) name() (string, error) {
	n, err := r.u32()
	if err != nil {
		return "", err
	}
	b, err := r.bytes(n)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(b) {
		return "", refuse("the module holds a name that isn't valid UTF-8")
	}
	return string(b), nil
}

func (r *reader) count(what string, limit int) (int, error) {
	n, err := r.u32()
	if err != nil {
		return 0, err
	}
	if uint64(n) > uint64(r.left()) {
		return 0, cutShort("the module declares %s %s, more than the %s bytes left to hold them", permission.GroupDigits(uint64(n)), what, permission.GroupDigits(uint64(r.left())))
	}
	if limit > 0 && uint64(n) > uint64(limit) {
		return 0, refuse("the module declares %s %s; ABI 1 allows at most %s", permission.GroupDigits(uint64(n)), what, permission.GroupDigits(uint64(limit)))
	}
	return int(n), nil
}

func preparse(data []byte) (*moduleInfo, error) {
	if len(data) > maxModuleBytes {
		return nil, refuse("the module is larger than %d MiB, the most ABI 1 allows", maxModuleBytes>>20)
	}
	if !bytes.HasPrefix(data, wasmMagic) {
		return nil, refuse("isn't a WebAssembly module")
	}
	if len(data) < len(wasmMagic)+len(wasmVersion1) {
		return nil, cutShort("it ends inside its header")
	}
	if bytes.Equal(data[4:8], componentMark) {
		return nil, refuse("is a WebAssembly component; build a WASI preview 1 core module instead")
	}
	if !bytes.Equal(data[4:8], wasmVersion1) {
		return nil, refuse("isn't a WebAssembly 2.0 core module")
	}
	info := &moduleInfo{}
	r := &reader{data: data, pos: 8}
	last := 0
	for r.left() > 0 {
		id, err := r.byte()
		if err != nil {
			return nil, err
		}
		size, err := r.u32()
		if err != nil {
			return nil, err
		}
		body, err := r.bytes(size)
		if err != nil {
			return nil, cutShort("a section is longer than the module")
		}
		if id != sectionCustom {
			order, known := sectionOrder[id]
			if !known {
				return nil, refuse("the module holds a section of id %d, which WebAssembly 2.0 doesn't have", id)
			}
			if order <= last {
				return nil, refuse("the module's sections are out of order or repeated")
			}
			last = order
		}
		if err := info.section(id, &reader{data: body}); err != nil {
			if errors.Is(err, errTruncated) {
				return nil, cutShort("section %d ends in the middle of a declaration", id)
			}
			return nil, err
		}
	}
	if info.bodies != len(info.functions) {
		return nil, refuse("the module declares %d functions but holds %d bodies", len(info.functions), info.bodies)
	}
	if info.functionNames > uint32(len(info.imports)+len(info.functions)) {
		return nil, refuse("the name section names %s functions; the module has %s", permission.GroupDigits(uint64(info.functionNames)), permission.GroupDigits(uint64(len(info.imports)+len(info.functions))))
	}
	return info, nil
}

func (m *moduleInfo) section(id byte, r *reader) error {
	switch id {
	case sectionCustom:
		return m.custom(r)
	case sectionType:
		return m.typeSection(r)
	case sectionImport:
		return m.importSection(r)
	case sectionFunction:
		return m.functionSection(r)
	case sectionTable:
		return tableSection(r)
	case sectionMemory:
		return m.memorySection(r)
	case sectionGlobal:
		return globalSection(r)
	case sectionExport:
		return m.exportSection(r)
	case sectionStart:
		_, err := r.u32()
		return err
	case sectionElement:
		return elementSection(r)
	case sectionCode:
		return m.codeSection(r)
	case sectionData:
		return dataSection(r)
	}
	_, err := r.u32()
	return err
}

func (m *moduleInfo) typeSection(r *reader) error {
	n, err := r.count("types", maxTypes)
	if err != nil {
		return err
	}
	for range n {
		form, err := r.byte()
		if err != nil {
			return err
		}
		if form != typeFunc {
			return refuse("the module declares a type that isn't a function type, which WebAssembly 2.0 doesn't have")
		}
		params, err := valueTypes(r, "parameters")
		if err != nil {
			return err
		}
		results, err := valueTypes(r, "results")
		if err != nil {
			return err
		}
		m.types = append(m.types, funcType{params: params, results: results})
	}
	return nil
}

func valueTypes(r *reader, what string) ([]byte, error) {
	n, err := r.count(what+" in one type", maxTypeArity)
	if err != nil {
		return nil, err
	}
	types, err := r.bytes(uint32(n))
	if err != nil {
		return nil, err
	}
	for _, t := range types {
		if !valueType(t) {
			return nil, refuse("the module uses a value type (0x%02x) WebAssembly 2.0 doesn't have", t)
		}
	}
	return types, nil
}

func valueType(t byte) bool {
	switch t {
	case valueI32, valueI64, valueF32, valueF64, valueV128, refFunc, refExtern:
		return true
	}
	return false
}

func (m *moduleInfo) importSection(r *reader) error {
	n, err := r.count("imports", maxImports)
	if err != nil {
		return err
	}
	for range n {
		module, err := r.name()
		if err != nil {
			return err
		}
		name, err := r.name()
		if err != nil {
			return err
		}
		kind, err := r.byte()
		if err != nil {
			return err
		}
		if kind != externFunc {
			return refuse("imports %s.%s, which isn't a function: a module imports no memory, table or global", module, name)
		}
		typeOf, err := r.u32()
		if err != nil {
			return err
		}
		m.imports = append(m.imports, importEntry{module: module, name: name, typeOf: typeOf})
	}
	return nil
}

func (m *moduleInfo) functionSection(r *reader) error {
	n, err := r.count("functions", maxFunctions)
	if err != nil {
		return err
	}
	if len(m.imports)+n > maxFunctions {
		return refuse("the module declares %s functions, imported and defined; ABI 1 allows at most %s", permission.GroupDigits(uint64(len(m.imports)+n)), permission.GroupDigits(maxFunctions))
	}
	for range n {
		t, err := r.u32()
		if err != nil {
			return err
		}
		m.functions = append(m.functions, t)
	}
	return nil
}

func limits(r *reader, what string) (uint64, uint64, bool, error) {
	flag, err := r.byte()
	if err != nil {
		return 0, 0, false, err
	}
	if flag != limitsMin && flag != limitsMinMax {
		return 0, 0, false, refuse("the module declares a shared or 64-bit %s, which ABI 1 refuses", what)
	}
	low, err := r.u32()
	if err != nil {
		return 0, 0, false, err
	}
	if flag == limitsMin {
		return uint64(low), 0, false, nil
	}
	high, err := r.u32()
	return uint64(low), uint64(high), true, err
}

func tableSection(r *reader) error {
	n, err := r.count("tables", maxTables)
	if err != nil {
		return err
	}
	var entries uint64
	for range n {
		ref, err := r.byte()
		if err != nil {
			return err
		}
		if ref != refFunc && ref != refExtern {
			return refuse("the module declares a table of a type WebAssembly 2.0 doesn't have")
		}
		low, high, hasMax, err := limits(r, "table")
		if err != nil {
			return err
		}
		if hasMax {
			low = max(low, high)
		}
		entries += low
	}
	if entries > maxTableEntries {
		return refuse("the module's tables hold %s entries; ABI 1 allows at most %s", permission.GroupDigits(entries), permission.GroupDigits(maxTableEntries))
	}
	return nil
}

func (m *moduleInfo) memorySection(r *reader) error {
	n, err := r.count("memories", 0)
	if err != nil {
		return err
	}
	for range n {
		low, _, _, err := limits(r, "memory")
		if err != nil {
			return err
		}
		if low > maxInitialPages {
			return refuse("the module's memory starts at %s pages; ABI 1 allows at most %s (512 MiB)", permission.GroupDigits(low), permission.GroupDigits(maxInitialPages))
		}
		m.initialPages = uint32(low)
	}
	m.memories += n
	return nil
}

func globalSection(r *reader) error {
	n, err := r.count("globals", maxGlobals)
	if err != nil {
		return err
	}
	for range n {
		t, err := r.byte()
		if err != nil {
			return err
		}
		if !valueType(t) {
			return refuse("the module declares a global of a type WebAssembly 2.0 doesn't have")
		}
		if _, err := r.byte(); err != nil {
			return err
		}
		if err := constExpr(r); err != nil {
			return err
		}
	}
	return nil
}

const (
	opGlobalGet = 0x23
	opI32Const  = 0x41
	opI64Const  = 0x42
	opF32Const  = 0x43
	opF64Const  = 0x44
	opRefNull   = 0xd0
	opRefFunc   = 0xd2
	opVector    = 0xfd
	opV128Const = 12
	f32Bytes    = 4
	f64Bytes    = 8
	v128Bytes   = 16
)

func constExpr(r *reader) error {
	for {
		op, err := r.byte()
		if err != nil {
			return err
		}
		switch op {
		case opEnd:
			return nil
		case opI32Const, opI64Const:
			err = r.skipSigned()
		case opF32Const:
			_, err = r.bytes(f32Bytes)
		case opF64Const:
			_, err = r.bytes(f64Bytes)
		case opGlobalGet, opRefFunc:
			_, err = r.u32()
		case opRefNull:
			_, err = r.byte()
		case opVector:
			var sub uint32
			if sub, err = r.u32(); err == nil {
				if sub != opV128Const {
					return refuse("the module holds an instruction that isn't allowed in a constant")
				}
				_, err = r.bytes(v128Bytes)
			}
		default:
			return refuse("the module holds an instruction that isn't allowed in a constant")
		}
		if err != nil {
			return err
		}
	}
}

func (m *moduleInfo) exportSection(r *reader) error {
	n, err := r.count("exports", maxExports)
	if err != nil {
		return err
	}
	for range n {
		name, err := r.name()
		if err != nil {
			return err
		}
		kind, err := r.byte()
		if err != nil {
			return err
		}
		index, err := r.u32()
		if err != nil {
			return err
		}
		m.exports = append(m.exports, exportEntry{name: name, kind: kind, index: index})
	}
	return nil
}

const (
	elemActiveFuncs = iota
	elemPassiveFuncs
	elemActiveTableFuncs
	elemDeclaredFuncs
	elemActiveExprs
	elemPassiveExprs
	elemActiveTableExprs
	elemDeclaredExprs
)

func elementSection(r *reader) error {
	n, err := r.count("element segments", maxElementSegments)
	if err != nil {
		return err
	}
	var entries uint64
	for range n {
		flag, err := r.u32()
		if err != nil {
			return err
		}
		if flag > elemDeclaredExprs {
			return refuse("the module holds an element segment WebAssembly 2.0 doesn't have")
		}
		if flag == elemActiveTableFuncs || flag == elemActiveTableExprs {
			if _, err := r.u32(); err != nil {
				return err
			}
		}
		if flag == elemActiveFuncs || flag == elemActiveTableFuncs || flag == elemActiveExprs || flag == elemActiveTableExprs {
			if err := constExpr(r); err != nil {
				return err
			}
		}
		if flag != elemActiveFuncs && flag != elemActiveExprs {
			if _, err := r.byte(); err != nil {
				return err
			}
		}
		count, err := r.count("element entries", 0)
		if err != nil {
			return err
		}
		entries += uint64(count)
		if entries > maxElementEntries {
			return refuse("the module's element segments hold more than %s entries, the most ABI 1 allows", permission.GroupDigits(maxElementEntries))
		}
		for range count {
			if flag < elemActiveExprs {
				_, err = r.u32()
			} else {
				err = constExpr(r)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *moduleInfo) codeSection(r *reader) error {
	if len(r.data) > maxCodeBytes {
		return refuse("the module's code section is %s bytes; ABI 1 allows at most %s (8 MiB)", permission.GroupDigits(uint64(len(r.data))), permission.GroupDigits(maxCodeBytes))
	}
	n, err := r.count("function bodies", maxFunctions)
	if err != nil {
		return err
	}
	var all uint64
	for i := range n {
		size, err := r.u32()
		if err != nil {
			return err
		}
		if size > maxBodyBytes {
			return refuse("function %d's body is %s bytes; ABI 1 allows at most %s (1 MiB)", i, permission.GroupDigits(uint64(size)), permission.GroupDigits(maxBodyBytes))
		}
		body, err := r.bytes(size)
		if err != nil {
			return err
		}
		br := &reader{data: body}
		groups, err := br.count("local groups", 0)
		if err != nil {
			return err
		}
		var locals uint64
		for range groups {
			c, err := br.u32()
			if err != nil {
				return err
			}
			if _, err := br.byte(); err != nil {
				return err
			}
			locals += uint64(c)
			if locals > maxLocalsOne {
				return refuse("function %d declares more than %s locals; ABI 1 allows at most %s in one function", i, permission.GroupDigits(maxLocalsOne), permission.GroupDigits(maxLocalsOne))
			}
		}
		all += locals
		if all > maxLocalsAll {
			return refuse("the module declares more than %s locals in all; ABI 1 allows at most %s", permission.GroupDigits(maxLocalsAll), permission.GroupDigits(maxLocalsAll))
		}
	}
	m.bodies = n
	return nil
}

const (
	dataActive = iota
	dataPassive
	dataActiveMemory
)

func dataSection(r *reader) error {
	n, err := r.count("data segments", maxDataSegments)
	if err != nil {
		return err
	}
	for range n {
		flag, err := r.u32()
		if err != nil {
			return err
		}
		switch flag {
		case dataActive:
			err = constExpr(r)
		case dataPassive:
		case dataActiveMemory:
			if _, err = r.u32(); err == nil {
				err = constExpr(r)
			}
		default:
			return refuse("the module holds a data segment WebAssembly 2.0 doesn't have")
		}
		if err != nil {
			return err
		}
		size, err := r.u32()
		if err != nil {
			return err
		}
		if _, err := r.bytes(size); err != nil {
			return err
		}
	}
	return nil
}

func (m *moduleInfo) custom(r *reader) error {
	name, err := r.name()
	if err != nil {
		return err
	}
	if name != "name" {
		return nil
	}
	for r.left() > 0 {
		id, err := r.byte()
		if err != nil {
			return err
		}
		size, err := r.u32()
		if err != nil {
			return err
		}
		body, err := r.bytes(size)
		if err != nil {
			return err
		}
		sub := &reader{data: body}
		switch id {
		case nameSectionFunction:
			n, err := sub.count("function names", 0)
			if err != nil {
				return err
			}
			m.functionNames = max(m.functionNames, uint32(n))
		case nameSectionLocal:
			if err := localNames(sub); err != nil {
				return err
			}
		}
	}
	return nil
}

func localNames(r *reader) error {
	n, err := r.count("functions with local names", maxFunctions)
	if err != nil {
		return err
	}
	for range n {
		if _, err := r.u32(); err != nil {
			return err
		}
		names, err := r.count("local names", maxLocalNamesOne)
		if err != nil {
			return err
		}
		for range names {
			if _, err := r.u32(); err != nil {
				return err
			}
			if _, err := r.name(); err != nil {
				return err
			}
		}
	}
	return nil
}
