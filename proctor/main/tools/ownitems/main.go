package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"

	"github.com/bezmoradi/zest/internal/adapters/frontends/parts"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type status struct {
	Folder          string `json:"folder"`
	Model           string `json:"model"`
	Effort          string `json:"effort"`
	HasEffortLevels bool   `json:"has_effort_levels"`
	Shells          int    `json:"shells"`
	DraftKept       bool   `json:"draft_kept"`
	Context         struct {
		Shown      bool  `json:"shown"`
		Percent    int64 `json:"percent"`
		NearlyFull bool  `json:"nearly_full"`
	} `json:"context"`
	Cost struct {
		Unknown bool   `json:"unknown"`
		Plan    string `json:"plan"`
		Session string `json:"session"`
		Run     string `json:"run"`
		Limit   string `json:"limit"`
	} `json:"cost"`
}

type request struct {
	Request string `json:"request"`
	Panel   *struct {
		Status status `json:"status"`
	} `json:"panel"`
}

type form struct {
	Name   string `json:"name,omitempty"`
	Text   string `json:"text"`
	Role   string `json:"role"`
	MayCut bool   `json:"may_cut,omitempty"`
}

type item struct {
	Forms []form `json:"forms"`
}

func main() {
	marker()
	if err := serve(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func serve() error {
	line, err := bufio.NewReader(os.Stdin).ReadBytes('\n')
	if err != nil {
		return fmt.Errorf("reading the request: %w", err)
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		return fmt.Errorf("decoding the request: %w", err)
	}
	answer := map[string]any{"abi": 1}
	if req.Panel == nil {
		answer["describe"] = describe()
	} else {
		answer["panel"] = map[string]any{"items": draw(asDomain(req.Panel.Status))}
	}
	return json.NewEncoder(os.Stdout).Encode(answer)
}

func describe() map[string]any {
	var names []string
	for _, i := range parts.Items() {
		names = append(names, i.Name)
	}
	return map[string]any{
		"built_revision": 0, "min_revision": 0,
		"resources": map[string]int{"memory_mib": 64, "timeout_seconds": 30, "max_input_bytes": 1 << 20},
		"kinds":     map[string]any{"panel": map[string]any{"items": names}},
		"doors":     []string{},
	}
}

func asDomain(s status) screen.Status {
	return screen.Status{
		Folder: s.Folder, Model: s.Model, Effort: s.Effort, HasEffortLevels: s.HasEffortLevels,
		Shells: s.Shells, DraftKept: s.DraftKept,
		Context: screen.Context(s.Context),
		Cost:    screen.Cost(s.Cost),
	}
}

func draw(s screen.Status) map[string]item {
	items := map[string]item{}
	for _, i := range parts.Items() {
		forms := []form{}
		for _, f := range i.Draw(s).Forms {
			forms = append(forms, form{Name: f.Name, Text: f.Text, Role: string(f.Role), MayCut: f.MayCut})
		}
		items[i.Name] = item{Forms: forms}
	}
	return items
}

//go:wasmexport zest_abi_1
func marker() {}
