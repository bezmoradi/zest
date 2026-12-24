package configs

import (
	"slices"
	"strings"
	"time"
)

const (
	HookTurnEnd        = "turn_end"
	HookBeforeTool     = "before_tool"
	HookAfterTool      = "after_tool"
	DefaultHookTimeout = 60 * time.Second
)

var hookEvents = []string{HookTurnEnd, HookBeforeTool, HookAfterTool}

type Hook struct {
	Event          string
	Command        []string
	ShellLine      string
	Timeout        time.Duration
	timeoutWritten bool
	Tools          []string
	Parallel       bool
}

func (d *userDecoder) hooks(doc map[string]any) error {
	tables, err := d.entries(doc, "hooks")
	if err != nil {
		return err
	}
	for i, table := range tables {
		hook, err := d.hook(entryName("hooks", i), table)
		if err != nil {
			return err
		}
		d.user.Hooks = append(d.user.Hooks, hook)
	}
	return nil
}

func (d *userDecoder) hook(where string, table map[string]any) (Hook, error) {
	if err := d.entryKeys(where, table, "event", "command", "timeout_seconds", "tools", "parallel"); err != nil {
		return Hook{}, err
	}
	event, err := d.requiredText(where, table, "event")
	if err != nil {
		return Hook{}, err
	}
	if !slices.Contains(hookEvents, event) {
		return Hook{}, d.err("%s: event must be %s, got %q", where, orList(hookEvents), event)
	}
	hook := Hook{Event: event, Timeout: DefaultHookTimeout}
	if line, isString := table["command"].(string); isString {
		if strings.TrimSpace(line) == "" {
			return Hook{}, d.err("%s: command as one string must be a shell line, such as \"make check\", not an empty or blank one", where)
		}
		if strings.ContainsRune(line, 0) {
			return Hook{}, d.err("%s: command as one string contains a NUL character", where)
		}
		hook.ShellLine, hook.Command = line, []string{"sh", "-c", line}
	} else if hook.Command, err = d.argv(where, table); err != nil {
		return Hook{}, err
	}
	seconds, err := d.whole(table, "timeout_seconds", 1, MaxTimeoutSeconds, "seconds")
	if err != nil {
		return Hook{}, prefixed(err, where+": ")
	}
	if seconds != 0 {
		hook.Timeout = time.Duration(seconds) * time.Second
		hook.timeoutWritten = true
	}
	if hook.Tools, err = d.hookTools(where, event, table); err != nil {
		return Hook{}, err
	}
	if raw, ok := table["parallel"]; ok {
		if hook.Parallel, ok = raw.(bool); !ok {
			return Hook{}, d.err("%s: parallel must be true or false, got %s", where, show(raw))
		}
	}
	return hook, nil
}

func (d *userDecoder) hookTools(where, event string, table map[string]any) ([]string, error) {
	raw, ok := table["tools"]
	if !ok {
		return nil, nil
	}
	if event == HookTurnEnd {
		return nil, d.err("%s: tools applies only to before_tool and after_tool hooks, not to a turn_end hook", where)
	}
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return nil, d.err("%s: tools must be an array of 1 or more tool names, such as [\"search\", \"read\"]; leave it out to run the hook for every tool", where)
	}
	tools := make([]string, 0, len(list))
	for i, item := range list {
		name, ok := item.(string)
		if !ok || name == "" || !PrintableASCII(name) {
			return nil, d.err("%s: tools item %d must be a tool's exact name, such as \"bash\", got %s", where, i+1, show(item))
		}
		if slices.Contains(tools, name) {
			return nil, d.err("%s: tools names %s twice", where, Quote(name))
		}
		tools = append(tools, name)
	}
	return tools, nil
}
