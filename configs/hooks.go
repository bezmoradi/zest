package configs

import "time"

const (
	HookTurnEnd        = "turn_end"
	HookBeforeTool     = "before_tool"
	DefaultHookTimeout = 60 * time.Second
)

type Hook struct {
	Event   string
	Command []string
	Timeout time.Duration
}

func (d *userDecoder) hooks(doc map[string]any) error {
	tables, err := d.entries(doc, "hooks")
	if err != nil {
		return err
	}
	for i, table := range tables {
		where := entryName("hooks", i)
		if err := d.entryKeys(where, table, "event", "command", "timeout_seconds"); err != nil {
			return err
		}
		event, err := d.requiredText(where, table, "event")
		if err != nil {
			return err
		}
		if event != HookTurnEnd && event != HookBeforeTool {
			return d.err("%s: event must be %s, got %q", where, orList([]string{HookTurnEnd, HookBeforeTool}), event)
		}
		command, err := d.argv(where, table)
		if err != nil {
			return err
		}
		seconds, err := d.whole(table, "timeout_seconds", 1, MaxTimeoutSeconds, "seconds")
		if err != nil {
			return prefixed(err, where+": ")
		}
		timeout := DefaultHookTimeout
		if seconds != 0 {
			timeout = time.Duration(seconds) * time.Second
		}
		d.user.Hooks = append(d.user.Hooks, Hook{Event: event, Command: command, Timeout: timeout})
	}
	return nil
}
