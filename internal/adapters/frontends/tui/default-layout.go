package tui

import screen "github.com/bezmoradi/zest/internal/core/screen/domain"

var underScreen = screen.Line{
	Left: []string{"folder", screen.ReadOnly, screen.Autopilot, "model", "context", "cost", "shells"},
	GivesWay: []screen.Step{
		{Item: "folder", Share: 3}, {Item: "shells"}, {Item: "cost"}, {Item: "context"},
		{Item: "model", Form: "default"}, {Item: "model", Form: "effort"}, {Item: "model"},
		{Item: "folder"}, {Item: screen.Autopilot, Form: screen.NoLimits},
	},
}
