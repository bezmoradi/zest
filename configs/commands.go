package configs

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	inputName       = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	inputReference  = regexp.MustCompile(`^\{([a-z][a-z0-9_]{0,63})\}$`)
	inputInsideText = regexp.MustCompile(`\{[a-z][a-z0-9_]{0,63}\}`)
)

func (d *userDecoder) entries(doc map[string]any, key string) ([]map[string]any, error) {
	raw, ok := doc[key]
	if !ok {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, d.err("%s must be an array of tables, each starting with [[%s]]", key, key)
	}
	out := make([]map[string]any, 0, len(list))
	for i, item := range list {
		table, ok := item.(map[string]any)
		if !ok {
			return nil, d.err("%s entry %d must be a table, starting with [[%s]]", key, i+1, key)
		}
		out = append(out, table)
	}
	return out, nil
}

func (d *userDecoder) entryKeys(where string, table map[string]any, allowed ...string) error {
	k, ok := unknownKey(table, allowed...)
	if !ok {
		return nil
	}
	return d.err("%s: unknown key %q; it takes %s", where, k, plainList(allowed))
}

func (d *userDecoder) argv(where string, table map[string]any) ([]string, error) {
	const shape = `the program and its arguments, such as ["make", "check"]`
	raw, ok := table["command"]
	if !ok {
		return nil, d.err("%s: command is missing; it is an array of strings, %s", where, shape)
	}
	if _, isString := raw.(string); isString {
		return nil, d.err("%s: command must be an array of strings, %s, not one shell line", where, shape)
	}
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return nil, d.err("%s: command must be an array of 1 or more strings, %s", where, shape)
	}
	args := make([]string, 0, len(list))
	for i, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, d.err("%s: command argument %d must be a string, got %s", where, i+1, show(item))
		}
		if strings.ContainsRune(s, 0) {
			return nil, d.err("%s: command argument %d contains a NUL character", where, i+1)
		}
		args = append(args, s)
	}
	if strings.TrimSpace(args[0]) == "" {
		return nil, d.err("%s: command must start with a program, not an empty or blank string", where)
	}
	return args, nil
}

func (d *userDecoder) requiredText(where string, table map[string]any, key string) (string, error) {
	raw, ok := table[key]
	if !ok {
		return "", d.err("%s: %s is missing", where, key)
	}
	s, ok := raw.(string)
	if !ok {
		return "", d.err("%s: %s must be a string, got %s", where, key, show(raw))
	}
	return s, nil
}

func entryName(key string, i int) string {
	return fmt.Sprintf("%s entry %d", key, i+1)
}

const (
	toolsKey = "tools"
	hooksKey = "hooks"
)

var listKeys = []string{allowKey, denyKey, askKey, toolsKey, hooksKey, allowMCPKey, allowExtKey, mcpServersKey, telemetryHeadersKey}

func toolsValue(c Config) string {
	names := make([]string, len(c.User.Tools))
	for i, t := range c.User.Tools {
		names[i] = Quote(t.Name)
	}
	return "[" + strings.Join(names, ", ") + "]"
}

func hooksValue(c Config) string {
	hooks := make([]string, len(c.User.Hooks))
	for i, h := range c.User.Hooks {
		hooks[i] = hookText(h, true)
	}
	return "[" + strings.Join(hooks, ", ") + "]"
}

func hookText(h Hook, withDefaults bool) string {
	command := Quote(h.ShellLine)
	if h.ShellLine == "" {
		command = tomlArray(h.Command)
	}
	extra := ""
	if withDefaults || h.timeoutWritten {
		extra += fmt.Sprintf(", timeout_seconds = %d", int64(h.Timeout.Seconds()))
	}
	if len(h.Tools) > 0 {
		extra += ", tools = " + tomlArray(h.Tools)
	}
	if h.Parallel {
		extra += ", parallel = true"
	}
	return fmt.Sprintf("{ event = %s, command = %s%s }", Quote(h.Event), command, extra)
}

func tomlArray(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = Quote(s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
