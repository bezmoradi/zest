package ports

type SessionNotes interface {
	Notes(sessionID string) (string, error)
	SetNotes(sessionID, text string) error
}
