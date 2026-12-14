package ports

import "context"

type AutopilotSwitch interface {
	Autopilot() bool
	SetAutopilot(ctx context.Context, on bool) error
}
