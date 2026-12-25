package domain

import (
	"fmt"
	"slices"
	"strconv"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	maxNamedCommitted   = 5
	committedNotice     = "this command committed %s, whose %s; if %s holds a secret, take it out of the commit before you push"
	committedUnreadText = "Zest couldn't check whether this command committed files whose names suggest secrets: %v"
)

type CommitMark struct {
	Log  string
	Size int64
}

func CommittedSecrets(added, hiddenKeys []string) string {
	var named []string
	for _, path := range added {
		if permission.SecretToRead(path) {
			named = append(named, strconv.Quote(HideKeysInProse(path, hiddenKeys)))
		}
	}
	slices.Sort(named)
	named = slices.Compact(named)
	if len(named) == 0 {
		return ""
	}
	suggests, which := "name suggests secrets", "it"
	if len(named) > 1 {
		suggests, which = "names suggest secrets", "one"
	}
	return fmt.Sprintf(committedNotice, FirstNamed(named, maxNamedCommitted), suggests, which)
}

func CommittedUnread(err error) string {
	return fmt.Sprintf(committedUnreadText, err)
}
