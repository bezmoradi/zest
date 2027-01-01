package domain

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	tempFolderVariable = "TMPDIR"
	deviceFolder       = "/dev"
	oneOrMoreAnything  = "*?."
)

var (
	userTempFolder = regexp.MustCompile(`^/private/var/folders/[^/]+/[^/]+/T$`)
	inUserTemp     = regexp.MustCompile(`^(/private/var/folders/[^/]+/[^/]+/T)/([^/]+)`)
	bracketPattern = regexp.MustCompile(`\[[^/]*\]`)
)

func UserTempFolder(real string) bool {
	return userTempFolder.MatchString(real)
}

func (s Spot) inUserTemp(reached string) bool {
	found := inUserTemp.FindStringSubmatch(reached)
	if found == nil || s.Places.OwnsFolder == nil || !s.Places.OwnsFolder(found[1]) {
		return false
	}
	if strings.Trim(bracketPattern.ReplaceAllString(found[2], ""), oneOrMoreAnything) == "" {
		return false
	}
	if within(s.Root, found[1]) || within(s.RealRoot, found[1]) {
		return false
	}
	kept := append([]string{s.Places.Home}, s.Places.Own...)
	return !slices.ContainsFunc(kept, func(folder string) bool {
		return folder != "" && slices.ContainsFunc(s.spellings(folder), func(spelled string) bool { return overlaps(reached, spelled) })
	})
}

func overlaps(pattern, folder string) bool {
	if within(pattern, folder) {
		return true
	}
	parts := strings.Split(filepath.Clean(pattern), string(filepath.Separator))
	names := strings.Split(filepath.Clean(folder), string(filepath.Separator))
	if len(parts) > len(names) {
		return false
	}
	for i, part := range parts {
		if !SameName(part, names[i]) && !globMatches(FoldName(part), FoldName(names[i])) {
			return false
		}
	}
	return true
}
