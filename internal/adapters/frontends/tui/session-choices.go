package tui

import (
	"slices"
	"sync"
)

type SessionChoices struct {
	mu     sync.Mutex
	chosen map[settingKind]string
}

var keptByReload = []settingKind{settingTheme, settingNotify, settingVerbosity, settingModel, settingEffort, settingLimit}

func (c *SessionChoices) valueOf(kind settingKind) (value string, chosen bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	value, chosen = c.chosen[kind]
	return value, chosen
}

func (c *SessionChoices) has(kind settingKind) bool {
	_, chosen := c.valueOf(kind)
	return chosen
}

func (c *SessionChoices) set(kind settingKind, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.chosen == nil {
		c.chosen = map[settingKind]string{}
	}
	c.chosen[kind] = value
}

func (c *SessionChoices) drop(kind settingKind) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.chosen, kind)
}

func (c *SessionChoices) keeps(kind settingKind) bool {
	return slices.Contains(keptByReload, kind) && c.has(kind)
}

func (c *SessionChoices) KeptKeys(provider string) []string {
	var keys []string
	for _, kind := range keptByReload {
		if s, known := findSetting(func(s setting) bool { return s.kind == kind }); known && c.has(kind) {
			keys = append(keys, s.keyFor(provider))
		}
	}
	return keys
}
