package domain

import conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"

type Draft struct {
	Text   string
	Paths  []string
	Pastes []DraftPaste
	Images []DraftImage
}

type DraftPaste struct {
	Label string
	Text  string
}

type DraftImage struct {
	Label string
	Image conversation.Image
}
