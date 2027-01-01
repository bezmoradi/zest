package tui

import (
	"bytes"
	"encoding/json/jsontext"
	"path/filepath"
	"slices"
	"strconv"
)

const rewrittenVersion = "1"

func RewriteTheme(dir, name string, own Standard) (old, fresh []byte, ok bool) {
	old, err := readFolderFile(filepath.Join(dir, name+ThemeFileSuffix))
	if err != nil {
		return nil, nil, false
	}
	start, end, found := oldVersionIn(old)
	if !found {
		return nil, nil, false
	}
	fresh = slices.Concat(old[:start], []byte(strconv.Itoa(themeSchemaVersion)), old[end:])
	_, problem, err := parseTheme(name, fresh, own)
	return old, fresh, problem == "" && err == nil
}

func oldVersionIn(data []byte) (start, end int64, found bool) {
	in := jsontext.NewDecoder(bytes.NewReader(data))
	if token, err := in.ReadToken(); err != nil || token.Kind() != '{' {
		return 0, 0, false
	}
	for in.PeekKind() == '"' {
		key, err := in.ReadToken()
		if err != nil {
			return 0, 0, false
		}
		isVersion := key.String() == "schema_version"
		value, err := in.ReadValue()
		if err != nil {
			return 0, 0, false
		}
		if isVersion {
			end := in.InputOffset()
			return end - int64(len(value)), end, string(value) == rewrittenVersion
		}
	}
	return 0, 0, false
}
