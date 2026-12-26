package domain

import (
	"bytes"
	"strconv"
	"strings"
)

func Plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func CountOf(n int, one, many string) string {
	return strconv.Itoa(n) + " " + Plural(n, one, many)
}

func FirstNamed(names []string, most int) string {
	return firstOf(names, most, len(names))
}

func firstOf(names []string, most, total int) string {
	named := strings.Join(names[:min(len(names), most)], ", ")
	if more := total - most; more > 0 {
		named += " and " + strconv.Itoa(more) + " more"
	}
	return named
}

type LineCounter struct {
	breaks int
	open   bool
}

func (c *LineCounter) Write(p []byte) (int, error) {
	if len(p) > 0 {
		c.breaks += bytes.Count(p, []byte{'\n'})
		c.open = p[len(p)-1] != '\n'
	}
	return len(p), nil
}

func (c *LineCounter) Lines() int {
	if c.open {
		return c.breaks + 1
	}
	return c.breaks
}
