package domain

import "strings"

func JoinAnd(items []string) string {
	return joinList(items, " and ")
}

func JoinOr(items []string) string {
	return joinList(items, " or ")
}

func joinList(items []string, last string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + last + items[len(items)-1]
}
