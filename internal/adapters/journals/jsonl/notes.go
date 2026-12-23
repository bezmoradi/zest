package jsonl

const (
	notesSuffix           = ".notes.md"
	builderNotesSuffix    = ".builder-notes.md"
	notesTempInfix        = ".notes-"
	builderNotesTempInfix = ".builder-notes-"
	maxNotesBytes         = 256 << 10
)

var (
	mainNotes    = sideFile{suffix: notesSuffix, infix: notesTempInfix, name: "session notes", limit: maxNotesBytes}
	builderNotes = sideFile{suffix: builderNotesSuffix, infix: builderNotesTempInfix, name: "builder's notes", limit: maxNotesBytes}
)

type BuilderNotes struct {
	store *Store
}

func (s *Store) BuilderNotes() BuilderNotes {
	return BuilderNotes{store: s}
}

func (b BuilderNotes) Notes(sessionID string) (string, error) {
	text, _, err := b.store.readSideFile(builderNotes, sessionID)
	return text, err
}

func (b BuilderNotes) SetNotes(sessionID, text string) error {
	return b.store.writeSideFile(builderNotes, sessionID, text)
}

func (b BuilderNotes) Copy(from, to string) error {
	text, err := b.Notes(from)
	if err != nil || text == "" {
		return err
	}
	return b.SetNotes(to, text)
}

func (s *Store) Notes(sessionID string) (string, error) {
	text, _, err := s.readSideFile(mainNotes, sessionID)
	return text, err
}

func (s *Store) SetNotes(sessionID, text string) error {
	return s.writeSideFile(mainNotes, sessionID, text)
}
