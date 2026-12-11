package ports

import "context"

type Clipboard interface {
	ReadImage(ctx context.Context) ([]byte, error)
}
