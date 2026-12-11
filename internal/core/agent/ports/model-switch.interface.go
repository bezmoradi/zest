package ports

import "context"

type ModelSwitch interface {
	SetModel(ctx context.Context, model string) error
}
