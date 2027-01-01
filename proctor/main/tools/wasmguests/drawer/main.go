//go:build wasip1

package main

import (
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

const (
	describedFirst = `{"abi":1,"describe":{"built_revision":0,"min_revision":0,"resources":{"memory_mib":64,"timeout_seconds":30,"max_input_bytes":65536},"kinds":{`
	describedLast  = `},"doors":["files.read:{project}","http:127.0.0.1","clock"]}}`
)

var kinds = `"view":{},"answer":{}`

var _ = zestABI1

//go:wasmexport zest_abi_1
func zestABI1() {}

//go:wasmimport zest http
func zestHTTP(ptr unsafe.Pointer, n uint32) uint32

//go:wasmimport zest result
func zestResult(ptr unsafe.Pointer, n uint32) uint32

func main() {
	line, err := io.ReadAll(os.Stdin)
	if err != nil {
		fail("reading the request: "+err.Error(), 1)
	}
	request := string(line)
	switch kind := field(request, "request"); kind {
	case "describe":
		reply(describedFirst + kinds + describedLast)
	case "view", "answer":
		draw(request, field(request, "root"), kind+".txt")
	case "completion":
		draw(request, field(request, "root"), "completion.txt")
	case "command":
		_, chosen, _ := strings.Cut(request, `"chosen":[`)
		chosen, _, _ = strings.Cut(chosen, "]")
		file := field(request, "name")
		if chosen != "" {
			file += "-" + strconv.Itoa(strings.Count(chosen, `","`)+1)
		}
		draw(request, field(request, "root"), file+".txt")
	default:
		fail("an unknown request: "+kind, 1)
	}
}

func draw(request, root, file string) {
	text, err := os.ReadFile(root + "/" + file)
	if err != nil {
		fail("reading "+file+": "+err.Error(), 1)
	}
	var values []string
	for _, name := range []string{"tool", "state", "exit_code", "input", "word"} {
		values = append(values, "{"+name+"}", field(request, name))
	}
	_, gets, _ := strings.Cut(request, `"`+field(request, "request")+`":`)
	values = append(values, "{gets}", inside(strings.ReplaceAll(strings.TrimSpace(gets), root, "ROOT")))
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	for ; len(lines) > 0 && strings.HasPrefix(lines[0], "#"); lines = lines[1:] {
		order, rest, _ := strings.Cut(strings.TrimPrefix(lines[0], "#"), " ")
		switch order {
		case "http":
			values = append(values, "{door}", inside(askHTTP(rest)))
		case "read":
			values = append(values, "{door}", inside(readFile(root+"/"+rest)))
		case "sleep":
			seconds, err := strconv.Atoi(rest)
			if err != nil {
				fail("sleep: "+err.Error(), 1)
			}
			time.Sleep(time.Duration(seconds) * time.Second)
		case "fail":
			fail(rest, 3)
		case "long":
			values = append(values, "{long}", strings.Repeat("x", 1<<20))
		case "rows":
			count, err := strconv.Atoi(rest)
			if err != nil {
				fail("rows: "+err.Error(), 1)
			}
			var rows []string
			for at := range count {
				rows = append(rows, `{"name":"row-`+strconv.Itoa(at+1)+`"}`)
			}
			values = append(values, "{rows}", strings.Join(rows, ","))
		default:
			fail("an unknown order: "+order, 1)
		}
	}
	reply(strings.NewReplacer(values...).Replace(strings.Join(lines, " ")))
}

func field(request, name string) string {
	_, value, found := strings.Cut(request, `"`+name+`":`)
	if !found {
		return ""
	}
	if !strings.HasPrefix(value, `"`) {
		return value[:strings.IndexAny(value, ",}")]
	}
	for at := 1; at < len(value); at++ {
		switch value[at] {
		case '\\':
			at++
		case '"':
			return value[1:at]
		}
	}
	return ""
}

func inside(text string) string {
	quoted := strconv.Quote(text)
	return quoted[1 : len(quoted)-1]
}

func askHTTP(request string) string {
	data := []byte(request)
	answer := make([]byte, zestHTTP(unsafe.Pointer(&data[0]), uint32(len(data))))
	zestResult(unsafe.Pointer(&answer[0]), uint32(len(answer)))
	return string(answer)
}

func readFile(name string) string {
	data, err := os.ReadFile(name)
	if err != nil {
		return err.Error()
	}
	return string(data)
}

func reply(text string) {
	if _, err := os.Stdout.WriteString(text + "\n"); err != nil {
		os.Exit(1)
	}
}

func fail(why string, code int) {
	if _, err := os.Stderr.WriteString(why + "\n"); err != nil {
		os.Exit(1)
	}
	os.Exit(code)
}
