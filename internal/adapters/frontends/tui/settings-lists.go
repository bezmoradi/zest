package tui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	serversNone    = "No MCP servers yet. From your terminal: `zest config add mcp.servers '{name = \"files\", command = \"files-mcp\"}'`"
	afterReload    = "after `/reload` or `/new`"
	serverStillOn  = "in use until `/reload` or `/new`"
	serverFailed   = "didn't start; `/reload` tries again"
	serversIsolate = "Zest runs with `--isolate`, so it uses none of these"
	toolsNone      = "No command tools yet. From your terminal: `zest config add tools '{name = \"go_test\", description = \"Runs the Go tests.\", command = [\"go\", \"test\", \"./...\"]}'`"
	asCommandLimit = ", as Command timeout"
	cleanLeavesOut = "Zest started with `--clean`, so it uses none of these"
)

type MCPServer struct {
	Name   string
	On     bool
	InUse  bool
	Failed bool
	Own    bool
}

type CommandTool struct {
	Name    string
	Key     string
	Timeout time.Duration
	Own     bool
	Waits   bool
}

func serversSummary(servers []MCPServer) string {
	on := 0
	for _, s := range servers {
		if s.On {
			on++
		}
	}
	var parts []string
	if on > 0 {
		parts = append(parts, strconv.Itoa(on)+" on")
	}
	if off := len(servers) - on; off > 0 {
		parts = append(parts, strconv.Itoa(off)+" off")
	}
	return strings.Join(parts, ", ")
}

func toolsSummary(tools []CommandTool) string {
	if len(tools) == 0 {
		return ""
	}
	own := 0
	for _, t := range tools {
		if t.Own {
			own++
		}
	}
	summary := agentdomain.CountOf(len(tools), "tool", "tools")
	if own > 0 {
		summary += ", " + strconv.Itoa(own) + " with a limit"
	}
	return summary
}

func (m *model) readLists(p *settingsPanel) error {
	servers, err := m.cfg.Settings.MCPServers()
	if err != nil {
		return err
	}
	tools, err := m.cfg.Settings.CommandTools()
	if err != nil {
		return err
	}
	rules, err := m.cfg.Settings.SavedRules()
	if err != nil {
		return err
	}
	p.values[autopilotAsksKey] = ConfigKey{Value: askKindsSummary(rules.Kinds)}
	p.values[serversKey] = ConfigKey{Value: serversSummary(servers)}
	p.values[toolsKey] = ConfigKey{Value: toolsSummary(tools)}
	return nil
}

func (m *model) savedIn() string {
	return "Saved in " + shortPath(m.reveal(m.cfg.Settings.File()), m.home)
}

func (m *model) savedForReload() []screen.Value {
	facts := details(m.savedIn() + appliesItself)
	if m.cfg.Clean {
		facts = append(facts, value(screen.Warning, cleanLeavesOut))
	}
	return facts
}

func (m *model) serversScreen() listScreen {
	s := listScreen{actions: actions{}}
	servers, err := m.cfg.Settings.MCPServers()
	if err != nil {
		s.problem = m.errorText(err)
	}
	isolated := m.cfg.Permissions().Isolate
	for _, server := range servers {
		row := screen.Record{Name: m.reveal(server.Name), Text: []screen.Value{value(screen.Plain, onOff(server.On))}, Action: s.actions.named("turn", m.turnServerRow(server))}
		switch {
		case isolated || m.cfg.Clean:
		case server.On && server.Failed:
			row.Text = append(row.Text, quiet(separator), value(screen.Warning, serverFailed))
		case server.On == server.InUse:
		case server.Own && m.isApplying():
			row.Text = append(row.Text, quiet(separator), value(screen.Warning, m.appliesWord()))
		case server.On:
			row.Text = append(row.Text, quiet(separator), value(screen.Warning, afterReload))
		default:
			row.Text = append(row.Text, quiet(separator), value(screen.Warning, serverStillOn))
		}
		s.rows = append(s.rows, row)
	}
	if err == nil && len(servers) == 0 {
		s.facts = details(serversNone)
	}
	s.facts = append(s.facts, m.savedForReload()...)
	if isolated {
		s.facts = append(s.facts, value(screen.Warning, serversIsolate))
	}
	return s
}

func (m *model) turnServerRow(server MCPServer) func() tea.Cmd {
	return func() tea.Cmd {
		turn := func(on bool) way {
			return way{name: onOff(on), enter: func() tea.Cmd {
				m.turnServer(server.Name, on)
				return nil
			}}
		}
		m.askChoice(m.reveal(server.Name), turn(false), turn(true))
		if server.On {
			m.panel.pick = 1
		}
		return nil
	}
}

func (m *model) turnServer(name string, on bool) {
	settings, wrote := m.cfg.Settings, false
	m.saveOnScreen(func(ctx context.Context) (err error) {
		wrote, err = settings.TurnMCPServer(ctx, name, on)
		return err
	}, func() {
		if !wrote {
			m.nothingWritten(m.reveal(name) + " is already " + onOff(on) + " in the config file")
			return
		}
		m.entrySaved([]cell{{"turned the MCP server ", asDetail}, {m.reveal(name), asValue}, {" " + onOff(on) + ", saved in the config file", asDetail}}, "")
	})
}

func (t CommandTool) limit() string {
	shown := durationWords(t.Timeout)
	if !t.Own {
		shown += asCommandLimit
	}
	return shown
}

func (m *model) toolsScreen() listScreen {
	s := listScreen{actions: actions{}}
	tools, err := m.cfg.Settings.CommandTools()
	if err != nil {
		s.problem = m.errorText(err)
	}
	for _, tool := range tools {
		row := screen.Record{Name: m.reveal(tool.Name), Text: []screen.Value{value(screen.Plain, tool.limit())}, Action: s.actions.named("set the limit", m.toolTimeRow(tool))}
		if tool.Waits && !m.cfg.Clean {
			row.Text = append(row.Text, quiet(separator), value(screen.Warning, afterReload))
		}
		s.rows = append(s.rows, row)
	}
	if err == nil && len(tools) == 0 {
		s.facts = details(toolsNone)
	}
	s.facts = append(s.facts, m.savedForReload()...)
	return s
}

func (m *model) toolTimeRow(tool CommandTool) func() tea.Cmd {
	return func() tea.Cmd {
		value, prefix := "", defaultPrefix
		if tool.Own {
			prefix = savedPrefix
			value = strconv.Itoa(int(tool.Timeout / time.Second))
		}
		m.askValue(m.reveal(tool.Name), prefix+tool.limit()+separator+unitSeconds.asks()+panelKeyText+separator+keysBack, value, func(seconds string) {
			m.saveToolTime(tool, seconds)
		})
		return nil
	}
}

func (m *model) saveToolTime(tool CommandTool, seconds string) {
	name, key := m.reveal(tool.Name), tool.Key
	settings := m.cfg.Settings
	if seconds == "" {
		var done KeyUnset
		m.saveOnScreen(func(ctx context.Context) (err error) {
			done, err = settings.UnsetKey(ctx, key)
			return err
		}, func() {
			if !done.Wrote {
				m.nothingWritten(name + isNotSet)
				return
			}
			m.entrySaved(valueRemoved(name), "")
		})
		return
	}
	saved := ""
	m.saveOnScreen(func(ctx context.Context) (err error) {
		if saved, err = settings.SetKey(ctx, key, seconds); err != nil {
			return toolTimeError{cause: err, key: key, name: name}
		}
		return nil
	}, func() { m.entrySaved(written(name, unitSeconds.shown(saved)), "") })
}

type toolTimeError struct {
	cause     error
	key, name string
}

func (e toolTimeError) Error() string { return keyNamed(e.cause.Error(), e.key, e.name) }

func (e toolTimeError) Unwrap() error { return e.cause }

func (s setting) isList() bool {
	return slices.Contains([]settingKind{settingAskKinds, settingServers, settingTools}, s.kind)
}
