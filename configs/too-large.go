package configs

import (
	"bytes"
	"maps"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const (
	numberTooLarge = "number is too large"
	tooLargeMarker = "zest: this number is too large"
	numberRunes    = "0123456789abcdefABCDEFxob_+-"
)

func tooLargeKey(data []byte, de *toml.DecodeError) string {
	if !strings.Contains(de.Error(), numberTooLarge) {
		return ""
	}
	row, col := de.Position()
	lines := bytes.Split(data, []byte("\n"))
	if row < 1 || row > len(lines) || col < 1 || col > len(lines[row-1]) {
		return ""
	}
	line := lines[row-1]
	after := bytes.TrimLeft(line[col-1:], numberRunes)
	lines[row-1] = slices.Concat(line[:col-1], []byte(`"`+tooLargeMarker+`"`), after)
	var doc map[string]any
	if err := toml.Unmarshal(bytes.Join(lines, []byte("\n")), &doc); err != nil {
		return ""
	}
	return strings.Join(pathTo(tooLargeMarker, doc), ".")
}

func pathTo(marker string, value any) []string {
	switch v := value.(type) {
	case string:
		if v == marker {
			return []string{}
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			if rest := pathTo(marker, v[key]); rest != nil {
				return append([]string{key}, rest...)
			}
		}
	case []any:
		for _, entry := range v {
			if rest := pathTo(marker, entry); rest != nil {
				return rest
			}
		}
	}
	return nil
}
