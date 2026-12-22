package domain

import conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"

const KeyInPromptNotice = "hid the API key in your message: neither the model nor the session gets it"

type Prompt struct {
	Text   string
	Typed  string
	Skill  string
	Images []conversation.Image
}

func (p Prompt) WithoutKeys(keys []string) (Prompt, bool) {
	text, typed := HideKeys(p.Text, keys), HideKeys(p.Typed, keys)
	hidden := text != p.Text || typed != p.Typed
	p.Text, p.Typed = text, typed
	return p, hidden
}

func (p Prompt) Shown() string {
	if p.Typed != "" {
		return p.Typed
	}
	return p.Text
}
