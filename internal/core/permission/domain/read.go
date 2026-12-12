package domain

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const readSecretDescription = "inside the project, secret-looking name: always asks"

var secretNames = []string{".env", ".netrc", ".npmrc", ".pypirc"}

var secretPrefixes = []string{".env.", "id_rsa"}

var secretSuffixes = []string{".pem", ".key"}

func SecretName(path string) bool {
	if path == "" {
		return false
	}
	name := strings.ToLower(filepath.Base(path))
	has := func(list []string, match func(string, string) bool) bool {
		return slices.ContainsFunc(list, func(part string) bool { return match(name, part) })
	}
	return slices.Contains(secretNames, name) || has(secretPrefixes, strings.HasPrefix) || has(secretSuffixes, strings.HasSuffix)
}

func ReadLocation(inside bool, path, real string) Location {
	switch {
	case !inside:
		return LocationOutside
	case SecretName(path) || SecretName(real):
		return LocationProtected
	}
	return LocationInside
}

func (r FileRead) RunsWithoutAsking() bool {
	return r.Location == LocationInside && !SecretName(r.Path) && !SecretName(r.Real)
}

func (r FileRead) SavedOutputOf(folder string) bool {
	if folder == "" {
		return false
	}
	rel, err := filepath.Rel(folder, r.Real)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

func (r FileRead) Where() string {
	if r.Location == LocationProtected {
		return readSecretDescription
	}
	return r.Location.Describe()
}

func (r FileRead) Range() string {
	first := max(r.Offset, 1)
	switch {
	case r.Limit > 0:
		return "lines " + strconv.Itoa(first) + "-" + strconv.Itoa(first+r.Limit-1)
	case r.Offset > 1:
		return "from line " + strconv.Itoa(first)
	}
	return "from the start"
}
