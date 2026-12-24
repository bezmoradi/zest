package gitdir

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"time"
)

const (
	indexHeader     = 12
	oidSize         = 20
	entryFixed      = 62
	modifiedOffset  = 8
	deviceOffset    = 16
	inodeOffset     = 20
	modeOffset      = 24
	sizeOffset      = 36
	oidOffset       = 40
	flagsOffset     = 60
	extendedFlag    = 0x4000
	stageMask       = 0x3000
	nameLengthMask  = 0x0fff
	extendedVersion = 3
	extensionHeader = 8
)

var errIndexFormat = errors.New("the snapshot index has a format Zest can't read")

type indexEntry struct {
	name string
	mode uint32
	oid  []byte
	stat []byte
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

func readIndex(path string) (snapshotIndex, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return snapshotIndex{}, fmt.Errorf("reading the snapshot index: %w", err)
	}
	if len(data) < indexHeader+oidSize || !bytes.Equal(data[:4], []byte("DIRC")) {
		return snapshotIndex{}, errIndexFormat
	}
	version := binary.BigEndian.Uint32(data[4:8])
	if version < 2 || version > extendedVersion {
		return snapshotIndex{}, errIndexFormat
	}
	count := binary.BigEndian.Uint32(data[8:12])
	body := data[:len(data)-oidSize]
	idx := snapshotIndex{entries: make([]indexEntry, 0, count)}
	at := indexHeader
	for range count {
		entry, length, err := readEntry(body[at:], version)
		if err != nil {
			return snapshotIndex{}, err
		}
		idx.entries = append(idx.entries, entry)
		idx.size += int64(binary.BigEndian.Uint32(body[at+sizeOffset:]))
		at += length
	}
	for at < len(body) {
		if at+extensionHeader > len(body) || isRequired(body[at]) {
			return snapshotIndex{}, errIndexFormat
		}
		at += extensionHeader + int(binary.BigEndian.Uint32(body[at+4:]))
	}
	if at != len(body) {
		return snapshotIndex{}, errIndexFormat
	}
	return idx, nil
}

func readEntry(entry []byte, version uint32) (indexEntry, int, error) {
	if len(entry) < entryFixed {
		return indexEntry{}, 0, errIndexFormat
	}
	flags := binary.BigEndian.Uint16(entry[flagsOffset:])
	if flags&stageMask != 0 {
		return indexEntry{}, 0, errIndexFormat
	}
	start := entryFixed
	if flags&extendedFlag != 0 {
		if version < extendedVersion || len(entry) < entryFixed+2 || binary.BigEndian.Uint16(entry[entryFixed:]) != 0 {
			return indexEntry{}, 0, errIndexFormat
		}
		start += 2
	}
	end := start + int(flags&nameLengthMask)
	if end >= len(entry) {
		return indexEntry{}, 0, errIndexFormat
	}
	if flags&nameLengthMask == nameLengthMask {
		nul := bytes.IndexByte(entry[end:], 0)
		if nul < 0 {
			return indexEntry{}, 0, errIndexFormat
		}
		end += nul
	} else if entry[end] != 0 {
		return indexEntry{}, 0, errIndexFormat
	}
	length := (end + 8) &^ 7
	if length > len(entry) {
		return indexEntry{}, 0, errIndexFormat
	}
	return indexEntry{
		name: string(entry[start:end]),
		mode: binary.BigEndian.Uint32(entry[modeOffset:]),
		oid:  entry[oidOffset : oidOffset+oidSize],
		stat: entry[:oidOffset],
	}, length, nil
}

func isRequired(signature byte) bool {
	return signature >= 'a' && signature <= 'z'
}
