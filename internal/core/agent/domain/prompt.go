package domain

import conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"

type Prompt struct {
	Text   string
	Typed  string
	Skill  string
	Images []conversation.Image
}

func (p Prompt) Shown() string {
	if p.Typed != "" {
		return p.Typed
	}
	return p.Text
}
