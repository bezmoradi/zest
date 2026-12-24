package domain

import "strconv"

func Plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func CountOf(n int, one, many string) string {
	return strconv.Itoa(n) + " " + Plural(n, one, many)
}
