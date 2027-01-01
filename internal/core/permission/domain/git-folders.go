package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	gitHooksKey   = "core.hookspath"
	gitHubProgram = "gh"
	moveProgram   = "mv"
)

var (
	gitQuiet      = []string{"--no-pager", "-P", "--no-optional-locks"}
	gitKeepsFiles = []string{"add", "blame", "branch", "cat-file", "check-ignore", "commit", "describe", "diff", "fetch", "for-each-ref", "grep", "log", "ls-files", "ls-remote", "ls-tree", "merge-base", "push", "remote", "rev-list", "rev-parse", "shortlog", "show", "show-ref", "status", "tag"}
	gitMakesTrees = []string{cloneCommand, gitTrees}
	gitMovesTree  = []string{"", "core", "include", "includeif"}
)

func gitFolders(options []gitOption, settled map[string]string, folders []string) ([]string, bool) {
	for _, option := range options {
		switch {
		case option.missing:
			return nil, false
		case option.name == gitFolderFlag:
			folder, known := settled[option.value]
			if !known {
				folder = option.value
			}
			if folder == "" || Unread(folder) || climbs(folder) {
				return nil, false
			}
			next := make([]string, len(folders))
			for i, from := range folders {
				if next[i] = folder; !filepath.IsAbs(folder) {
					next[i] = filepath.Join(from, folder)
				}
			}
			folders = next
		case option.name == gitSettingFlag:
			section, _, _ := strings.Cut(strings.ToLower(opening(option.value)), ".")
			if !slices.Contains(gitConfigSafe, section) && !strings.HasPrefix(strings.ToLower(option.value), gitHooksKey+"=") {
				return nil, false
			}
		case !slices.Contains(gitQuiet, option.name):
			return nil, false
		}
	}
	return folders, true
}

func gitPrefixes(sub string, given gitWords) []string {
	if sub != "checkout-index" {
		return nil
	}
	var out []string
	for _, option := range given.given("--prefix") {
		if Unread(option.value) {
			out = append(out, option.value)
			continue
		}
		out = append(out, filepath.Dir(option.value+"."))
	}
	return out
}
