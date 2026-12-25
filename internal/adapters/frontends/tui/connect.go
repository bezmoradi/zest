package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	wayAnother    = "another"
	waySignOut    = "sign-out"
	anotherWay    = "Use another "
	accountWord   = " account"
	signOutWay    = "Sign out of "
	connectInUse  = "in use"
	connectTitle  = "Connect to "
	connectNote   = "another way to connect takes effect from the next /new"
	connectListed = "reading how you connect"
	connectBusy   = "Esc to stop"
	connectLeave  = "signing out"
)

type connection struct {
	provider string
	way      *SignIn
	key      string
	choices  []settingChoice
	pick     int
	run      *signInRun
}

func (m *model) chooseConnection(name string) {
	p, settings := m.panel, m.cfg.Settings
	var way *SignIn
	var key string
	m.saveInPanel(connectListed, func(ctx context.Context) (err error) {
		way, key, err = settings.Connection(ctx, name)
		return err
	}, func() {
		if way == nil {
			m.saveProvider(name)
			return
		}
		p.typed = false
		p.connect = m.connectionOf(name, way, key)
	})
}

func (m *model) connectionOf(name string, way *SignIn, key string) *connection {
	c := &connection{provider: name, way: way, key: key}
	from := ""
	if key != "" {
		from = "Set, from " + m.reveal(key)
	}
	c.choices = wayChoices(way, from, m.cfg.Sanitizer)
	if way.Account != nil {
		service := m.reveal(way.Service)
		c.choices = append(c.choices,
			settingChoice{value: wayAnother, cols: []string{anotherWay + service + accountWord}},
			settingChoice{value: waySignOut, cols: []string{signOutWay + service}})
	}
	if way.InUse {
		c.choices[0].cols[1] += separator + connectInUse
	} else if key != "" {
		c.pick = 1
	}
	return c
}

func (m *model) connectKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.panel
	c := p.connect
	stroke := k.Keystroke()
	if c.run != nil {
		if stroke == "esc" || stroke == "ctrl+c" {
			c.run.stop()
			c.run = nil
			return nil
		}
		return c.run.press(k)
	}
	switch stroke {
	case "esc", "ctrl+c", "left":
		p.connect, p.problem = nil, ""
	case "up":
		c.pick = (c.pick + len(c.choices) - 1) % len(c.choices)
	case "down":
		c.pick = (c.pick + 1) % len(c.choices)
	case "enter":
		return m.connect(c.choices[c.pick].value)
	}
	return nil
}

func (m *model) connect(value string) tea.Cmd {
	p := m.panel
	c := p.connect
	p.problem = ""
	run := c.way.Run
	switch value {
	case wayKey:
		m.connectWithKey()
		return nil
	case waySignOut:
		m.signOut()
		return nil
	case wayAnother:
		run = c.way.Another
	}
	var start tea.Cmd
	c.run, start = startSignIn(m.parent, c.way.Service, run, m.cfg.Sanitizer)
	return start
}

func (m *model) connectWithKey() {
	p := m.panel
	c := p.connect
	var key *ProviderKey
	m.saveInPanel(panelSaving, func(ctx context.Context) (err error) {
		key, err = c.way.UseKey(ctx)
		return err
	}, func() {
		if key == nil {
			m.saveProvider(c.provider)
			return
		}
		m.askProviderKey(c.provider, *key)
	})
}

func (m *model) signOut() {
	p := m.panel
	way := p.connect.way
	var said string
	m.saveInPanel(connectLeave, func(ctx context.Context) (err error) {
		said, err = way.SignOut(ctx)
		return err
	}, func() {
		m.panelLeft(p)
		m.commitDone([]span{{m.sanitize(said), m.th.plain}})
	})
}

func (m *model) onSignInEvent(msg signInEventMsg) tea.Cmd {
	done, next := msg.run.take(msg.event)
	if done == nil {
		return next
	}
	p := m.panel
	if m.quitting || p == nil || p.connect == nil || p.connect.run != msg.run {
		return nil
	}
	c := p.connect
	c.run = nil
	if done.err != nil {
		p.problem = m.sanitize(done.err.Error())
		return nil
	}
	if done.result.Key != "" {
		m.askProviderKey(c.provider, *c.way.Key)
		return m.checkProviderKey(done.result.Key)
	}
	p.signedIn = &done.result
	m.saveProvider(c.provider)
	return nil
}

func (m *model) sayAccount(service string, result *SignedIn) {
	if result == nil || result.Account == nil {
		return
	}
	m.commitDone([]span{{"signed in to " + m.reveal(service+result.Account.As()), m.th.plain}})
	for line := range strings.SplitSeq(m.sanitize(result.Note), "\n") {
		if line != "" {
			m.commitInfo([]span{{line, m.th.muted}})
		}
	}
	if result.ModelSaved {
		m.commitInfo([]span{{"model.id is now " + m.reveal(result.Model) + ", a model of the plan; /model changes it", m.th.muted}})
	}
}

func (m *model) connectLines() []string {
	th, p := m.th, m.panel
	c := p.connect
	title := connectTitle + m.providerLabel(c.provider)
	var lines []string
	switch {
	case c.run != nil:
		lines = wrapSpans([]span{{title, th.strong}, {separator + c.run.state() + separator + connectBusy, th.muted}}, m.width)
		lines = append(lines, c.run.lines(th, m.width)...)
	case p.stopSaving != nil:
		lines = wrapSpans([]span{{title, th.strong}, {separator + p.note + separator + connectBusy, th.muted}}, m.width)
	default:
		lines = wrapSpans([]span{{title, th.strong}, {separator + panelListKeys, th.muted}}, m.width)
		lines = append(lines, choiceRows(th, c.choices, c.pick, m.width).all()...)
		lines = append(lines, wrapSpans([]span{{connectNote, th.muted}}, m.width)...)
	}
	if m.runAsks() {
		lines = append(lines, wrapSpans([]span{{panelKeyAsked, th.warning}}, m.width)...)
	}
	if p.problem != "" {
		lines = append(lines, problemRows(th, p.problem, m.width)...)
	}
	return lines
}
