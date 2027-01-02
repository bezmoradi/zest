//go:build wasip1

package main

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"unsafe"
)

const maxCheckMessage = 500

var (
	doorFuncs  = map[string]func(unsafe.Pointer, uint32) uint32{}
	doorResult func(uint32) []byte
	misuses    = map[string]func(){}
)

func callDoor(door, request string) string {
	call, ok := doorFuncs[door]
	if !ok || doorResult == nil {
		return "no-import:" + door
	}
	data := []byte(request)
	var ptr unsafe.Pointer
	if len(data) > 0 {
		ptr = unsafe.Pointer(&data[0])
	}
	n := call(ptr, uint32(len(data)))
	return string(doorResult(n))
}

func runDoors(lines []string) []string {
	var out []string
	for _, l := range lines {
		door, request, ok := strings.Cut(strings.TrimSpace(l), " ")
		if !ok {
			continue
		}
		request = repeated(request)
		times := 1
		if count, rest, found := strings.Cut(door, ":"); found {
			n, err := strconv.Atoi(strings.TrimPrefix(count, "x"))
			if err != nil || n < 1 {
				out = append(out, "bad-count:"+count)
				continue
			}
			door, times = rest, n
		}
		var answer string
		for range times {
			if door == "fs" {
				answer = fileDoor(request)
				continue
			}
			if door == "misuse" {
				answer = misuse(request)
				continue
			}
			filled, err := withFiles(remembered(request))
			if err != nil {
				answer = "file-error:" + err.Error()
				continue
			}
			answer = callDoor(door, filled)
			remember(answer)
		}
		out = append(out, answer)
	}
	return out
}

func misuse(kind string) string {
	call, ok := misuses[kind]
	if !ok {
		return "no-misuse:" + kind
	}
	call()
	return "misused:" + kind
}

func doorFilter(text string) string {
	return strings.Join(runDoors(strings.Split(text, "\n")), "\n") + "\n"
}

func doorCheck(line string) {
	_, spec, found := strings.Cut(line, "##")
	if !found {
		respond("command_check", map[string]any{"action": "pass"})
		return
	}
	message := strings.Join(runDoors(strings.Split(spec, "##")), " | ")
	message = strings.ReplaceAll(message, "\n", " ")
	if len(message) > maxCheckMessage {
		message = message[:maxCheckMessage]
	}
	respond("command_check", map[string]any{"action": "warn", "message": message})
}

func repeated(request string) string {
	var b strings.Builder
	for {
		start := strings.Index(request, "{rep:")
		end := strings.IndexByte(request[max(start, 0):], '}')
		if start < 0 || end < 0 {
			b.WriteString(request)
			return b.String()
		}
		count, text, found := strings.Cut(request[start+len("{rep:"):start+end], ":")
		n, err := strconv.Atoi(count)
		if !found || err != nil || n < 0 {
			b.WriteString(request)
			return b.String()
		}
		b.WriteString(request[:start])
		b.WriteString(strings.Repeat(text, n))
		request = request[start+end+1:]
	}
}

func withFiles(request string) (string, error) {
	for {
		start := strings.Index(request, "{file:")
		if start < 0 {
			return request, nil
		}
		end := strings.IndexByte(request[start:], '}')
		if end < 0 {
			return request, nil
		}
		name := request[start+len("{file:") : start+end]
		data, err := os.ReadFile(requestRoot + "/" + name)
		if err != nil {
			return "", err
		}
		quoted, err := json.Marshal(string(data))
		if err != nil {
			return "", err
		}
		request = request[:start] + string(quoted[1:len(quoted)-1]) + request[start+end+1:]
	}
}

var memory = map[string]string{}

func remembered(request string) string {
	for name, value := range memory {
		request = strings.ReplaceAll(request, "{"+name+"}", value)
	}
	return request
}

func remember(answer string) {
	var got struct {
		OK map[string]any `json:"ok"`
	}
	if json.Unmarshal([]byte(answer), &got) != nil {
		return
	}
	for _, name := range []string{"local", "from"} {
		if v, ok := got.OK[name].(string); ok {
			memory[name] = v
			if _, port, found := strings.CutLast(v, ":"); found {
				memory[name+"_port"] = port
				if _, connected := got.OK["remote"]; name == "local" && !connected {
					memory["listener_port"] = port
				}
			}
		}
	}
}
