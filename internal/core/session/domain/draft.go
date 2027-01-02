package domain

import (
	"fmt"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type Draft struct {
	Text   string
	Paths  []string
	Pastes []DraftPaste
	Images []DraftImage
	Named  []DraftImage
	Cut    bool
}

type DraftPaste struct {
	Label string
	Text  string
}

type DraftImage struct {
	Label string
	Image conversation.Image
}

type DamagedDraftsError struct {
	Path string
	Err  error
}

func (e *DamagedDraftsError) Error() string {
	return fmt.Sprintf("its file is damaged. Delete %s to stop this message", e.Path)
}

func (e *DamagedDraftsError) Unwrap() error {
	return e.Err
}
