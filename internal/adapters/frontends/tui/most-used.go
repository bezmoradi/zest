package tui

import (
	"context"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const slowCountNotice = "still counting the command for the / list; when another Zest holds the file, this one waits for it, up to 10 seconds"

func (m *model) loadUses() {
	if m.cfg.Display.MostUsed == 0 {
		return
	}
	uses, err := m.cfg.Uses.Load()
	if err != nil {
		m.usesFailed("couldn't read which commands you use most", err)
		return
	}
	m.uses, m.menuFor = uses, ""
}

func (m *model) counted(name string, do func()) {
	m.using = name
	do()
	m.countUse(m.takeUse())
}

func (m *model) takeUse() string {
	name := m.using
	m.using = ""
	return name
}

func (m *model) countUse(name string) {
	if name == "" || m.cfg.Display.MostUsed == 0 {
		return
	}
	at := time.Now()
	var uses agentdomain.CommandUses
	job := m.save(func(ctx context.Context) (err error) {
		uses, err = m.cfg.Uses.Count(ctx, name, at)
		return err
	}, func(err error) {
		if err != nil {
			m.usesFailed("couldn't count "+name+" for the most used commands", err)
			return
		}
		m.uses = uses
	})
	job.slow, job.quiet = slowCountNotice, true
}

func (m *model) usesFailed(what string, err error) {
	if m.usesWarned {
		return
	}
	m.usesWarned = true
	m.commitWarning(what + ": " + m.errorText(err))
}

func (m *model) mostUsed() []slashCommand {
	items := map[string]slashCommand{}
	for _, c := range m.slashItems() {
		c.used = true
		items[c.name()] = c
	}
	names := m.uses.MostUsed(time.Now(), m.cfg.Display.MostUsed, func(name string) bool {
		_, ok := items[name]
		return ok
	})
	used := make([]slashCommand, 0, len(names))
	for _, name := range names {
		used = append(used, items[name])
	}
	return used
}
