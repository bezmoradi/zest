package gitdir

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"
)

const (
	indexHeader       = 12
	oidSize           = 20
	modifiedOffset    = 8
	deviceOffset      = 16
	inodeOffset       = 20
	modeOffset        = 24
	sizeOffset        = 36
	oidOffset         = 40
	flagsSize         = 2
	extendedFlag      = 0x4000
	stageMask         = 0x3000
	nameLengthMask    = 0x0fff
	extendedVersion   = 3
	shortNamesVersion = 4
	maxOffsetBytes    = 4
	maxNameLength     = 64 << 10
	extensionHeader   = 8
)

var errIndexFormat = errors.New("the index has a format Zest can't read")

type indexEntry struct {
	name string
	mode uint32
	oid  []byte
	stat []byte

	marked bool
}

func (e indexEntry) modified() int64 {
	seconds := binary.BigEndian.Uint32(e.stat[modifiedOffset:])
	nanoseconds := binary.BigEndian.Uint32(e.stat[modifiedOffset+4:])
	return time.Unix(int64(seconds), int64(nanoseconds)).UnixNano()
}

type snapshotIndex struct {
	entries []indexEntry
	size    int64
}

type parsedIndex struct {
	version    uint32
	entries    []indexEntry
	extensions []indexExtension
}

type indexExtension struct {
	name string
	data []byte
}

func (e indexExtension) required() bool {
	return e.name[0] >= 'a' && e.name[0] <= 'z'
}

func readIndex(path string) (snapshotIndex, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return snapshotIndex{}, fmt.Errorf("reading the snapshot index: %w", err)
	}
	parsed, err := parseIndex(data, oidSize)
	if err != nil {
		return snapshotIndex{}, err
	}
	if parsed.version == shortNamesVersion || slices.ContainsFunc(parsed.extensions, indexExtension.required) {
		return snapshotIndex{}, errIndexFormat
	}
	idx := snapshotIndex{entries: parsed.entries}
	for _, e := range idx.entries {
		if e.marked {
			return snapshotIndex{}, errIndexFormat
		}
		idx.size += int64(binary.BigEndian.Uint32(e.stat[sizeOffset:]))
	}
	return idx, nil
}

func parseIndex(data []byte, oid int) (parsedIndex, error) {
	if len(data) < indexHeader+oid || !bytes.Equal(data[:4], []byte("DIRC")) {
		return parsedIndex{}, errIndexFormat
	}
	version := binary.BigEndian.Uint32(data[4:8])
	if version < 2 || version > shortNamesVersion {
		return parsedIndex{}, errIndexFormat
	}
	count := int(binary.BigEndian.Uint32(data[8:12]))
	body := data[:len(data)-oid]
	if count > len(body)/(oidOffset+oid) {
		return parsedIndex{}, errIndexFormat
	}
	idx := parsedIndex{version: version, entries: make([]indexEntry, 0, count)}
	at, previous := indexHeader, ""
	for range count {
		entry, length, err := readEntry(body[at:], version, oid, previous)
		if err != nil {
			return parsedIndex{}, err
		}
		idx.entries = append(idx.entries, entry)
		previous = entry.name
		at += length
	}
	for at < len(body) {
		if at+extensionHeader > len(body) {
			return parsedIndex{}, errIndexFormat
		}
		start := at + extensionHeader
		length := int(binary.BigEndian.Uint32(body[at+4:]))
		if length > len(body)-start {
			return parsedIndex{}, errIndexFormat
		}
		idx.extensions = append(idx.extensions, indexExtension{name: string(body[at : at+4]), data: body[start : start+length]})
		at = start + length
	}
	return idx, nil
}

func readEntry(entry []byte, version uint32, oid int, previous string) (indexEntry, int, error) {
	start := oidOffset + oid + flagsSize
	if len(entry) < start {
		return indexEntry{}, 0, errIndexFormat
	}
	flags := binary.BigEndian.Uint16(entry[start-flagsSize:])
	marked := flags&stageMask != 0
	if flags&extendedFlag != 0 {
		if version < extendedVersion || len(entry) < start+flagsSize {
			return indexEntry{}, 0, errIndexFormat
		}
		marked = marked || binary.BigEndian.Uint16(entry[start:]) != 0
		start += flagsSize
	}
	kept := ""
	if version == shortNamesVersion {
		dropped, size := readOffset(entry[start:])
		if size == 0 || dropped > len(previous) {
			return indexEntry{}, 0, errIndexFormat
		}
		start += size
		kept = previous[:len(previous)-dropped]
	}
	nameLength := bytes.IndexByte(entry[start:], 0)
	if nameLength < 0 || len(kept)+nameLength > maxNameLength {
		return indexEntry{}, 0, errIndexFormat
	}
	end := start + nameLength
	length := end + 1
	if version != shortNamesVersion {
		length = (end + 8) &^ 7
	}
	name := kept + string(entry[start:end])
	if length > len(entry) || int(flags&nameLengthMask) != min(len(name), nameLengthMask) {
		return indexEntry{}, 0, errIndexFormat
	}
	return indexEntry{
		name:   name,
		mode:   binary.BigEndian.Uint32(entry[modeOffset:]),
		oid:    entry[oidOffset : oidOffset+oid],
		stat:   entry[:oidOffset],
		marked: marked,
	}, length, nil
}

func readOffset(data []byte) (value, size int) {
	for i, b := range data[:min(len(data), maxOffsetBytes)] {
		if i > 0 {
			value++
		}
		value = value<<7 | int(b&0x7f)
		if b&0x80 == 0 {
			return value, i + 1
		}
	}
	return 0, 0
}
