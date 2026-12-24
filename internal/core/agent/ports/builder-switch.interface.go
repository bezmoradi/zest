package ports

import "context"

type BuilderSwitch interface {
	BuilderOn() bool
	SetBuilder(ctx context.Context, on bool) error
}
