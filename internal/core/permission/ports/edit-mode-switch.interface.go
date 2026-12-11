package ports

import "context"

type EditModeSwitch interface {
	AcceptingEdits() bool
	SetEditMode(ctx context.Context, on bool) error
}
