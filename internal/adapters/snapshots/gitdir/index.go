package gitdir

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

const (
	indexHeader     = 12
	entryFixed      = 62
	sizeOffset      = 36
	flagsOffset     = 60
	extendedFlag    = 0x4000
	nameLengthMask  = 0x0fff
	extendedVersion = 3
)

var errIndexFormat = errors.New("the snapshot index has a format Zest can't read")

func indexedSize(path string) (int64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("reading the snapshot index: %w", err)
	}
	if len(data) < indexHeader || !bytes.Equal(data[:4], []byte("DIRC")) {
		return 0, errIndexFormat
	}
	version := binary.BigEndian.Uint32(data[4:8])
	if version < 2 || version > extendedVersion {
		return 0, errIndexFormat
	}
	count := binary.BigEndian.Uint32(data[8:12])
	var total int64
	at := indexHeader
	for range count {
		if at+entryFixed > len(data) {
			return 0, errIndexFormat
		}
		entry := data[at:]
		total += int64(binary.BigEndian.Uint32(entry[sizeOffset:]))
		flags := binary.BigEndian.Uint16(entry[flagsOffset:])
		fixed := entryFixed
		if flags&extendedFlag != 0 {
			fixed += 2
		}
		end := bytes.IndexByte(entry[min(fixed+int(flags&nameLengthMask), len(entry)):], 0)
		if end < 0 {
			return 0, errIndexFormat
		}
		length := fixed + int(flags&nameLengthMask) + end
		at += (length + 8) &^ 7
	}
	return total, nil
}
