package ports

type OldChats interface {
	ChatFolder(sessionID string) (string, error)
	SaveChat(sessionID string, compaction int64, text func() string) error
	KeepChats(sessionID string, compactions []int64) error
}
