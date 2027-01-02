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
	connectTitle  = "Connect to "
	connectNote   = "another way to connect takes effect from the next session"
	connectListed = "reading how you connect"
	connectLeave  = "signing out"
)

type connection struct {
	provider string
	way      *SignIn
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
	c := &connection{provider: name, way: way}
	from := ""
	if key != "" {
		from = "Set, from " + m.reveal(key)
	}
	c.choices = wayChoices(way, from, m.outside())
	if way.Account != nil {
		service := m.reveal(way.Service)
		c.choices = append(c.choices,
			choiceOf(wayAnother, anotherWay+service+accountWord),
			choiceOf(waySignOut, signOutWay+service))
	}
	if way.InUse {
		row := &c.choices[0].row
		row.Text = withMark(row.Text, inUseWord)
	} else if key != "" {
		c.pick = 1
	}
	return c
}

func (m *model) connectKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.panel
	c := p.connect
	stroke := strokeOf(k)
	if c.run != nil {
		if stroke == "esc" || stroke == "ctrl+c" {
			c.run.stop()
			c.run = nil
			return nil
		}
		return c.run.press(k)
	}
	c.pick, _ = moved(stroke, c.pick, len(c.choices))
	switch stroke {
	case "esc", "ctrl+c", "left":
		p.connect, p.problem = nil, ""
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
	c.run, start = startSignIn(m.parent, c.way.Service, run, m.outside())
	return start
}

func (m *model) connectWithKey() {
	p := m.panel
	c := p.connect
	var key *ProviderKey
	m.saveInPanel(keysSaving, func(ctx context.Context) (err error) {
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
		m.commitDone([]cell{{m.sanitize(said), asValue}})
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
		p.problem = m.errorText(done.err)
		return nil
	}
	p.signedIn = &done.result
	m.saveProvider(c.provider)
	return nil
}

func (m *model) sayAccount(service string, result *SignedIn) {
	if result == nil || result.Account == nil {
		return
	}
	m.commitDone([]cell{{"signed in to " + m.reveal(service+result.Account.As()), asValue}})
	for line := range strings.SplitSeq(m.sanitize(result.Note), "\n") {
		if line != "" {
			m.commitNote(line, asDetail)
		}
	}
	if result.ModelSaved {
		m.commitNote("the model is now "+m.reveal(result.Model)+", a model of the plan; `/model` changes it", asDetail)
	}
}

func (m *model) connectLines() []string {
	th, p := m.th, m.panel
	c := p.connect
	title := connectTitle + m.providerLabel(c.provider)
	var lines, asked []string
	if m.runAsks() {
		asked = warningLines(th, m.width, panelKeyAsked)
	}
	switch {
	case c.run != nil:
		lines = titleLines(th, m.width, title, c.run.state()+separator+keysStop)
		lines = append(append(lines, c.run.lines(th, m.width)...), asked...)
	case p.stopSaving != nil:
		lines = append(titleLines(th, m.width, title, p.note+separator+keysStop), asked...)
	default:
		lines = titleLines(th, m.width, title, keysPickBack)
		shown := choiceList(th, m.width, c.choices, c.pick)
		shown.notes = append(noteLines(th, m.width, connectNote), asked...)
		lines = append(lines, m.visibleChoices(shown, len(lines))...)
	}
	if p.problem != "" {
		lines = append(lines, problemRows(th, p.problem, m.width)...)
	}
	return lines
}
