package ports

import "io"

type ReviewStore interface {
	CreateReview(sessionID string) (io.WriteCloser, string, error)
}
