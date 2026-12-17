package ports

import "context"

type ReadOnlySwitch interface {
	ReadOnly() bool
	SetReadOnly(ctx context.Context, on bool) error
}
