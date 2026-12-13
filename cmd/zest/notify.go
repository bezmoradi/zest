package main

import (
	"os"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
)

func notifier(setting string) tui.Notifier {
	switch setting {
	case configs.NotifyOff:
		return tui.OffNotifier()
	case configs.NotifyBell:
		return tui.BellNotifier()
	}
	return tui.TerminalNotifier(os.Getenv)
}
