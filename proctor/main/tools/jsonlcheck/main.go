package main

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const toolFailed = 125

type problem struct {
	Line  int    `json:"line"`
	Error string `json:"error"`
}

type summary struct {
	ExitCode int            `json:"exit_code"`
	Lines    int            `json:"lines"`
	Invalid  []problem      `json:"invalid"`
	Types    []string       `json:"types"`
	Records  []any          `json:"records"`
	Longest  map[string]int `json:"longest"`
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	schemaPath, zestArgs, err := parseArgs(args)
	if err != nil {
		return fail(err)
	}
	schema, err := loadSchema(schemaPath)
	if err != nil {
		return fail(err)
	}
	zest, err := siblingZest()
	if err != nil {
		return fail(err)
	}
	var stdout bytes.Buffer
	cmd := exec.Command(zest, zestArgs...)
	cmd.Stdout = &stdout
	cmd.Stderr = os.Stderr
	code, err := exitCode(cmd.Run())
	if err != nil {
		return fail(fmt.Errorf("running %s: %w", zest, err))
	}
	out := check(schema, stdout.Bytes())
	out.ExitCode = code
	encoded, err := json.Marshal(out, json.Deterministic(true))
	if err != nil {
		return fail(fmt.Errorf("encoding the summary: %w", err))
	}
	if _, err := os.Stdout.Write(append(encoded, '\n')); err != nil {
		return fail(fmt.Errorf("writing the summary: %w", err))
	}
	return code
}

func fail(err error) int {
	fmt.Fprintf(os.Stderr, "zest-jsonl-check: %v\n", err)
	return toolFailed
}

func parseArgs(args []string) (string, []string, error) {
	if len(args) < 3 || args[0] != "--schema" || args[2] != "--" {
		return "", nil, errors.New("usage: zest-jsonl-check --schema FILE -- ZEST-ARGS")
	}
	return args[1], args[3:], nil
}

func loadSchema(path string) (*jsonschema.Schema, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening the schema: %w", err)
	}
	doc, err := jsonschema.UnmarshalJSON(f)
	if closeErr := f.Close(); closeErr != nil {
		return nil, errors.Join(fmt.Errorf("closing the schema %s: %w", path, closeErr), err)
	}
	if err != nil {
		return nil, fmt.Errorf("reading the schema %s: %w", path, err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolving the schema path: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	if err := c.AddResource(abs, doc); err != nil {
		return nil, fmt.Errorf("adding the schema: %w", err)
	}
	schema, err := c.Compile(abs)
	if err != nil {
		return nil, fmt.Errorf("compiling the schema %s: %w", path, err)
	}
	return schema, nil
}

func siblingZest() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("finding this program: %w", err)
	}
	self, err = filepath.EvalSymlinks(self)
	if err != nil {
		return "", fmt.Errorf("resolving this program: %w", err)
	}
	zest := filepath.Join(filepath.Dir(self), "zest")
	info, err := os.Stat(zest)
	if err != nil {
		return "", fmt.Errorf("no zest beside this program: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf("%s is not an executable file", zest)
	}
	return zest, nil
}

func exitCode(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return 0, err
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal()), nil
	}
	return exit.ExitCode(), nil
}

func check(schema *jsonschema.Schema, stdout []byte) summary {
	out := summary{Invalid: []problem{}, Types: []string{}, Records: []any{}, Longest: map[string]int{}}
	if len(stdout) == 0 {
		return out
	}
	text := string(stdout)
	complete := strings.HasSuffix(text, "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	out.Lines = len(lines)
	var spent int64
	var untold bool
	for i, line := range lines {
		n := i + 1
		if !complete && n == len(lines) {
			out.Invalid = append(out.Invalid, problem{Line: n, Error: "the last line has no line feed"})
		}
		record, typ, err := checkLine(schema, []byte(line))
		if err != nil {
			out.Invalid = append(out.Invalid, problem{Line: n, Error: err.Error()})
		}
		if record != nil {
			out.Records = append(out.Records, record)
			out.Types = append(out.Types, typ)
			out.Longest[typ] = max(out.Longest[typ], len(line))
			if usage, ok := record.(map[string]any); ok && typ == "usage" {
				if spent, err = addCost(usage, spent); err != nil {
					out.Invalid = append(out.Invalid, problem{Line: n, Error: err.Error()})
				}
				if untold, err = markAtLeast(usage, untold); err != nil {
					out.Invalid = append(out.Invalid, problem{Line: n, Error: err.Error()})
				}
			}
		}
	}
	return out
}

func addCost(usage map[string]any, spent int64) (int64, error) {
	cost, err := microUSD(usage, "cost_usd")
	if err != nil {
		return spent, err
	}
	run, err := microUSD(usage, "run_cost_usd")
	if err != nil {
		return spent, err
	}
	spent += cost
	if run != spent {
		return spent, fmt.Errorf("run_cost_usd is %d millionths of a dollar, but the usage records so far add up to %d", run, spent)
	}
	return spent, nil
}

func markAtLeast(usage map[string]any, untold bool) (bool, error) {
	untold = untold || usage["cost_unknown"] == true
	if marked := usage["run_cost_at_least"] == true; marked != untold {
		return untold, fmt.Errorf("run_cost_at_least is %t, but a usage record so far had cost_unknown: %t", marked, untold)
	}
	return untold, nil
}

func microUSD(usage map[string]any, field string) (int64, error) {
	usd, ok := usage[field].(float64)
	if !ok {
		return 0, fmt.Errorf("%s isn't a number", field)
	}
	return int64(math.Round(usd * 1e6)), nil
}

func checkLine(schema *jsonschema.Schema, line []byte) (any, string, error) {
	if len(line) == 0 {
		return nil, "", errors.New("empty line")
	}
	if !jsontext.Value(line).IsValid() {
		return nil, "", errors.New("not one valid JSON value with unique names and valid UTF-8")
	}
	var record any
	if err := json.Unmarshal(line, &record); err != nil {
		return nil, "", fmt.Errorf("decoding: %w", err)
	}
	typ := ""
	if obj, ok := record.(map[string]any); ok {
		if s, ok := obj["type"].(string); ok {
			typ = s
		}
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(line))
	if err != nil {
		return record, typ, fmt.Errorf("decoding for the schema: %w", err)
	}
	if err := schema.Validate(inst); err != nil {
		return record, typ, fmt.Errorf("schema: %s", strings.Join(strings.Fields(err.Error()), " "))
	}
	return record, typ, nil
}
