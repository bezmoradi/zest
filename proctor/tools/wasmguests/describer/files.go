//go:build wasip1

package main

import (
	"os"
	"strings"
	"time"
)

var requestRoot string

func fileDoor(request string) string {
	request = strings.ReplaceAll(request, "{root}", requestRoot)
	op, rest, _ := strings.Cut(request, " ")
	switch op {
	case "read":
		data, err := os.ReadFile(rest)
		return fileAnswer("read:"+string(data), err)
	case "write":
		name, text, _ := strings.Cut(rest, " ")
		return fileAnswer("wrote:"+name, os.WriteFile(name, []byte(text), 0o600))
	case "list":
		entries, err := os.ReadDir(rest)
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		return fileAnswer("list:"+strings.Join(names, ","), err)
	case "rename":
		from, to, _ := strings.Cut(rest, " ")
		return fileAnswer("renamed:"+from, os.Rename(from, to))
	case "delete":
		return fileAnswer("deleted:"+rest, os.Remove(rest))
	case "mkdir":
		return fileAnswer("made:"+rest, os.Mkdir(rest, 0o700))
	case "touch":
		then := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
		return fileAnswer("touched:"+rest, os.Chtimes(rest, then, then))
	}
	return "fs: unknown operation " + op
}

func fileAnswer(ok string, err error) string {
	if err != nil {
		return "err:" + err.Error()
	}
	return ok
}
