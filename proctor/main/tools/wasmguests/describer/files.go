//go:build wasip1

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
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
	case "fill":
		name, size, _ := strings.Cut(rest, " ")
		n, err := strconv.Atoi(size)
		if err != nil {
			return "fs: fill needs a size in bytes"
		}
		return fileAnswer("filled:"+name, os.WriteFile(name, make([]byte, n), 0o600))
	case "many":
		dir, count, _ := strings.Cut(rest, " ")
		n, err := strconv.Atoi(count)
		if err != nil {
			return "fs: many needs a count"
		}
		for i := range n {
			if err := os.WriteFile(fmt.Sprintf("%s/%d", dir, i), nil, 0o600); err != nil {
				return fmt.Sprintf("made:%d err:%v", i, err)
			}
		}
		return fmt.Sprintf("made:%d", n)
	case "each":
		dir, count, _ := strings.Cut(rest, " ")
		n, err := strconv.Atoi(count)
		if err != nil {
			return "fs: each needs a count"
		}
		refused := 0
		for i := range n {
			if err := os.WriteFile(fmt.Sprintf("%s/%d", dir, i), nil, 0o600); errors.Is(err, fs.ErrPermission) {
				refused++
			} else if err != nil {
				return fmt.Sprintf("refused:%d err:%v", refused, err)
			}
		}
		return fmt.Sprintf("refused:%d of %d", refused, n)
	case "sparse":
		name, offset, _ := strings.Cut(rest, " ")
		at, err := strconv.ParseInt(offset, 10, 64)
		if err != nil {
			return "fs: sparse needs an offset"
		}
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE, 0o600)
		if err != nil {
			return fileAnswer("", err)
		}
		_, err = f.WriteAt([]byte{1}, at)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return fileAnswer("sparse:"+name, err)
	case "link":
		target, name, _ := strings.Cut(rest, " ")
		return fileAnswer("linked:"+name, os.Symlink(target, name))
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
