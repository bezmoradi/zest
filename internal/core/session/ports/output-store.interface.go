package ports

import "io"

type OutputStore interface {
	OutputFolder(sessionID string) (string, error)
	CreateOutput(sessionID, callID string) (io.WriteCloser, string, error)
	CreateOriginal(sessionID, callID string) (io.WriteCloser, string, error)
}
