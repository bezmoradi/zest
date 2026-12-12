package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const ChecksumsName = "SHA256SUMS"

var ErrChecksums = errors.New("isn't a SHA256SUMS file, whose every line is a SHA-256 in lower-case hex, two spaces and a file name")

type Checksums map[string][sha256.Size]byte

func ParseChecksums(data []byte) (Checksums, error) {
	text := string(data)
	if !strings.HasSuffix(text, "\n") {
		return nil, fmt.Errorf("%w (it is empty, or its last line has no line feed)", ErrChecksums)
	}
	sums := Checksums{}
	for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		digest, name, ok := strings.Cut(line, "  ")
		if !ok || !lowerHexDigest(digest) || !plainFileName(name) {
			return nil, fmt.Errorf("%w (line %d isn't)", ErrChecksums, i+1)
		}
		if _, seen := sums[name]; seen {
			return nil, fmt.Errorf("%w (line %d names %s a second time)", ErrChecksums, i+1, name)
		}
		var sum [sha256.Size]byte
		if _, err := hex.Decode(sum[:], []byte(digest)); err != nil {
			return nil, fmt.Errorf("%w (line %d: %w)", ErrChecksums, i+1, err)
		}
		sums[name] = sum
	}
	return sums, nil
}

func lowerHexDigest(text string) bool {
	if len(text) != 2*sha256.Size {
		return false
	}
	for _, r := range text {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func plainFileName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	for _, r := range name {
		if (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '.' && r != '_' && r != '-' {
			return false
		}
	}
	return true
}
