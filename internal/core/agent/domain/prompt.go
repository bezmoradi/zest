package domain

import (
	"slices"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	KeyInPromptNotice = "hid the API key in your message: neither the model nor the session gets it"
	keyInSkillNotice  = "hid the API key in the skill's text: neither the model nor the session gets it"

	proseKeyMinBytes = 16
)

type Prompt struct {
	Text   string
	Typed  string
	Skill  string
	Images []conversation.Image
}

func HideKeysInProse(text string, keys []string) string {
	return HideKeys(text, slices.DeleteFunc(slices.Clone(keys), func(key string) bool { return len(key) < proseKeyMinBytes }))
}

type hiddenError struct {
	text string
	err  error
}

func (e hiddenError) Error() string { return e.text }

func (e hiddenError) Unwrap() error { return e.err }

func HideKeysInError(err error, keys []string) error {
	if err == nil {
		return nil
	}
	return hiddenError{text: HideKeysInProse(err.Error(), keys), err: err}
}

func HideKeysInReply(r conversation.Response, keys []string) conversation.Response {
	hide := func(data []byte) []byte {
		if len(data) == 0 {
			return data
		}
		return []byte(HideKeysInProse(string(data), keys))
	}
	r.Message.Blocks = slices.Clone(r.Message.Blocks)
	for i := range r.Message.Blocks {
		b := &r.Message.Blocks[i]
		b.Text = HideKeysInProse(b.Text, keys)
		b.ToolCall.Input = hide(b.ToolCall.Input)
		b.Provider.Raw = hide(b.Provider.Raw)
	}
	r.Web = slices.Clone(r.Web)
	for i := range r.Web {
		w := &r.Web[i]
		w.Target, w.Error = HideKeysInProse(w.Target, keys), HideKeysInProse(w.Error, keys)
	}
	return r
}

func (p Prompt) WithoutKeys(keys []string) (Prompt, string) {
	text, typed := HideKeysInProse(p.Text, keys), HideKeysInProse(p.Typed, keys)
	notice := ""
	switch {
	case text == p.Text && typed == p.Typed:
	case p.Skill != "" && typed == p.Typed:
		notice = keyInSkillNotice
	default:
		notice = KeyInPromptNotice
	}
	p.Text, p.Typed = text, typed
	p.Images = slices.Clone(p.Images)
	for i := range p.Images {
		p.Images[i].Name = HideKeysInProse(p.Images[i].Name, keys)
	}
	return p, notice
}

func (p Prompt) Shown() string {
	if p.Typed != "" {
		return p.Typed
	}
	return p.Text
}
