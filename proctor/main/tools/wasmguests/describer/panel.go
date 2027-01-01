//go:build wasip1

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type panelRequest struct {
	Root   string         `json:"root"`
	Status map[string]any `json:"status"`
}

func describePanel(d *description) {
	d.Kinds = map[string]any{"panel": map[string]any{"items": []string{"say", "more"}}}
}

func runPanel(p panelRequest) {
	if variant == "panel-hangs" {
		time.Sleep(time.Minute)
	}
	requestRoot = p.Root
	text, err := os.ReadFile(p.Root + "/panel.txt")
	if err != nil {
		fmt.Fprintln(os.Stderr, "reading panel.txt:", err)
		os.Exit(1)
	}
	values := fields("", p.Status)
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	for ; len(lines) > 0 && strings.HasPrefix(lines[0], "#"); lines = lines[1:] {
		order, rest, _ := strings.Cut(strings.TrimPrefix(lines[0], "#"), " ")
		switch order {
		case "door":
			values = append(values, "{door}", quotedInside(strings.Join(runDoors([]string{rest}), "")))
		case "sleep":
			seconds, err := strconv.Atoi(rest)
			if err != nil {
				fmt.Fprintln(os.Stderr, "sleep:", err)
				os.Exit(1)
			}
			time.Sleep(time.Duration(seconds) * time.Second)
		case "fail":
			fmt.Fprintln(os.Stderr, rest)
			os.Exit(3)
		case "pad":
			reply(strings.Repeat(" ", 100<<10))
		case "long":
			values = append(values, "{long}", strings.Repeat("x", mib))
		}
	}
	reply(strings.NewReplacer(values...).Replace(strings.Join(lines, " ")))
}

func fields(before string, from map[string]any) []string {
	var values []string
	for name, value := range from {
		if inner, ok := value.(map[string]any); ok {
			values = append(values, fields(before+name+".", inner)...)
			continue
		}
		values = append(values, "{"+before+name+"}", quotedInside(fmt.Sprint(value)))
	}
	return values
}

func quotedInside(text string) string {
	quoted, err := json.Marshal(text)
	if err != nil {
		fmt.Fprintln(os.Stderr, "quoting:", err)
		os.Exit(1)
	}
	return string(quoted[1 : len(quoted)-1])
}
