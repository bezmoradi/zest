package main

import (
	"errors"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

func ownKeys() []configs.KeySetting {
	var keys []configs.KeySetting
	for _, own := range screen.OwnKeys() {
		keys = append(keys, configs.KeySetting{Name: string(own.Action), Key: own.Key})
	}
	return keys
}

func ownKeyOfSetting(setting string) (screen.OwnKey, bool) {
	own := screen.OwnKeys()
	at := slices.IndexFunc(own, func(o screen.OwnKey) bool { return o.Action.Setting() == setting })
	if at < 0 {
		return screen.OwnKey{}, false
	}
	return own[at], true
}

func keysOf(settings []configs.KeySetting) screen.Shortcuts {
	keys := make(screen.Shortcuts, len(settings))
	for _, s := range settings {
		keys[screen.KeyAction(s.Name)] = s.Key
	}
	return keys
}

func checkKeys(keyOfCommands string, settings []configs.KeySetting) (string, error) {
	err := tui.CheckKeys(keysOf(settings), keyOfCommands)
	if refused, ok := errors.AsType[*screen.KeyError](err); ok {
		return refused.Setting, err
	}
	return "", err
}
