//go:build wasip1

package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

var (
	variant string
	doors   string
	seconds string
	hook    func()
	spins   int
)

const (
	mib           = 1 << 20
	schemaPadding = 64<<10 - 64
	textPadding   = 8 << 10
	bigAnswer     = `{"abi":1,"describe":{"built_revision":0,"min_revision":0,"resources":{"memory_mib":64,"timeout_seconds":30,"max_input_bytes":1048576},"kinds":{"command_check":{}},"doors":[]}}`
)

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
}

type resources struct {
	MemoryMiB      int `json:"memory_mib"`
	TimeoutSeconds int `json:"timeout_seconds"`
	MaxInputBytes  int `json:"max_input_bytes"`
}

type description struct {
	BuiltRevision *int           `json:"built_revision,omitempty"`
	MinRevision   int            `json:"min_revision"`
	Resources     resources      `json:"resources"`
	Kinds         map[string]any `json:"kinds"`
	Doors         []string       `json:"doors"`
}

type envelope struct {
	ABI      int          `json:"abi"`
	Describe *description `json:"describe,omitempty"`
	Error    *message     `json:"error,omitempty"`
	Noise    *int         `json:"_1a2b3c4d,omitempty"`
}

type message struct {
	Message string `json:"message"`
}

type sources struct {
	Sources []string `json:"sources"`
}

type toolKind struct {
	Tools []tool `json:"tools"`
}

func toolList(n, descBytes, schemaBytes int) toolKind {
	list := make([]tool, n)
	for i := range list {
		list[i] = tool{
			Name:        fmt.Sprintf("tool_%d", i+1),
			Description: strings.Repeat("d", descBytes),
			InputSchema: map[string]any{"type": "object", "description": strings.Repeat("s", schemaBytes)},
		}
	}
	return toolKind{Tools: list}
}

func answer() envelope {
	built := 0
	doorList := []string{}
	if doors != "" {
		doorList = strings.Split(doors, ",")
	}
	d := description{
		BuiltRevision: &built,
		Resources:     resources{MemoryMiB: 64, TimeoutSeconds: 30, MaxInputBytes: mib},
		Kinds:         map[string]any{"output_filter": sources{Sources: []string{"command"}}},
		Doors:         doorList,
	}
	empty := map[string]any{}
	switch variant {
	case "unknown-kind":
		d.Kinds = map[string]any{"prompt_check": map[string]any{"x": 1}, "command_check": empty}
	case "min99":
		d.MinRevision = 99
	case "built-missing":
		d.BuiltRevision = nil
	case "built-below-min":
		built = -1
	case "no-kind":
		d.Kinds = map[string]any{"prompt_check": empty}
	case "mem4096":
		d.Resources.MemoryMiB = 4096
	case "timeout601":
		d.Resources.TimeoutSeconds = 601
	case "bad-tool-name":
		kind := toolList(1, 10, 10)
		kind.Tools[0].Name = "Bad-Name"
		d.Kinds = map[string]any{"tool": kind}
	case "tools33":
		d.Kinds = map[string]any{"tool": toolList(33, 10, 10)}
	case "tools32":
		d.Kinds = map[string]any{"tool": toolList(32, textPadding, schemaPadding)}
	case "tool-text8193":
		d.Kinds = map[string]any{"tool": toolList(1, textPadding+1, 10)}
	case "tool-schema65537":
		d.Kinds = map[string]any{"tool": toolList(1, 10, 64<<10+1-len(`{"description":"","type":"object"}`))}
	case "input65535":
		d.Resources.MaxInputBytes = 64<<10 - 1
	case "mem16":
		d.Resources.MemoryMiB = 16
	default:
		describeKinds(&d)
	}
	if n, err := strconv.Atoi(seconds); err == nil {
		d.Resources.TimeoutSeconds = n
	}
	out := envelope{ABI: 1, Describe: &d}
	if variant == "envelope-noise" {
		noise := 7
		out.Noise = &noise
	}
	return out
}

func probe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "args=%q env=%q", os.Args, os.Environ())
	_, err := os.ReadDir("/")
	fmt.Fprintf(&b, " files=%v", err != nil)
	_, err = net.Listen("tcp", "127.0.0.1:0")
	fmt.Fprintf(&b, " listen=%v", err != nil)
	fmt.Fprintf(&b, " year=%d", time.Now().Year())
	buf := make([]byte, 8)
	_, err = rand.Read(buf)
	fmt.Fprintf(&b, " random=%s err=%v", hex.EncodeToString(buf), err)
	return b.String()
}

func main() {
	flag.Parse()
	line, err := bufio.NewReader(os.Stdin).ReadBytes('\n')
	if err != nil {
		fmt.Fprintln(os.Stderr, "reading the request:", err)
		os.Exit(1)
	}
	if serve(line) {
		return
	}
	if hook != nil {
		hook()
	}
	switch variant {
	case "loop":
		for spins >= 0 {
			spins++
		}
	case "chatty":
		fmt.Println("starting up")
	case "exit1":
		fmt.Fprintln(os.Stderr, "describer exits 1 on purpose")
		os.Exit(1)
	case "exit1-command":
		fmt.Fprintln(os.Stderr, "describer says `zest update --now`")
		os.Exit(1)
	case "alloc400", "alloc600":
		size := 400 * mib
		if variant == "alloc600" {
			size = 600 * mib
		}
		block := make([]byte, size)
		for i := 0; i < len(block); i += 4096 {
			block[i] = 1
		}
	case "probe":
		write(envelope{ABI: 1, Error: &message{Message: probe()}})
		return
	case "big":
		if _, err := os.Stdout.WriteString(bigAnswer + strings.Repeat(" ", 4*mib+1-len(bigAnswer))); err != nil {
			os.Exit(1)
		}
		return
	}
	write(answer())
}

func write(v envelope) {
	out, err := json.Marshal(v)
	if err == nil {
		_, err = fmt.Println(string(out))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var _ = zestABI1

//go:wasmexport zest_abi_1
func zestABI1() {}
