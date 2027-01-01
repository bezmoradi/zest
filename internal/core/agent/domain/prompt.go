package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	KeyInPromptNotice = "hid the API key in your message: neither the model nor the session gets it"
	keyInSkillNotice  = "hid the API key in the skill's text: neither the model nor the session gets it"

	proseKeyMinBytes = 16
	jsonBackslash    = `\\`
	jsonEscapable    = `/"\`
)

type Prompt struct {
	Text   string
	Typed  string
	ByUser []string
	Note   string
	Skill  string
	Images []conversation.Image

	FromZest bool
}

func HideKeysInProse(text string, keys []string) string {
	return HideKeys(text, KeysInProse(keys))
}

func KeysInProse(keys []string) []string {
	return slices.DeleteFunc(slices.Clone(keys), ShortKey)
}

func ShortKey(key string) bool {
	return len(key) < proseKeyMinBytes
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

func HideKeysInStop(s conversation.StopReason, keys []string) conversation.StopReason {
	s.Raw, s.Detail = HideKeysInProse(s.Raw, keys), HideKeysInProse(s.Detail, keys)
	return s
}

func HideKeysInReply(r conversation.Response, keys []string) conversation.Response {
	r.Stop = HideKeysInStop(r.Stop, keys)
	r.Message = hideKeysInMessage(r.Message, keys)
	r.Web = slices.Clone(r.Web)
	for i, call := range r.Web {
		r.Web[i] = HideKeysInWebCall(call, keys)
	}
	return r
}

func HideKeysInRequest(r conversation.Request, keys []string) conversation.Request {
	r.Messages = slices.Clone(r.Messages)
	for i, m := range r.Messages {
		if m.Role == conversation.RoleAssistant {
			r.Messages[i] = hideKeysInMessage(m, keys)
			continue
		}
		m.Blocks = slices.Clone(m.Blocks)
		for at := range m.Blocks {
			result := &m.Blocks[at].ToolResult
			result.CallID = HideKeysInProse(result.CallID, keys)
		}
		r.Messages[i] = m
	}
	return r
}

func hideKeysInMessage(m conversation.Message, keys []string) conversation.Message {
	m.Blocks = slices.Clone(m.Blocks)
	for i := range m.Blocks {
		b := &m.Blocks[i]
		if hidden := HideKeysInProse(b.Text, keys); hidden != b.Text {
			b.Text, b.Provider = hidden, conversation.ProviderData{}
		}
		b.ToolCall.ID, b.ToolCall.Name = HideKeysInProse(b.ToolCall.ID, keys), HideKeysInProse(b.ToolCall.Name, keys)
		b.ToolCall.Input = hideKeysInJSON(b.ToolCall.Input, keys)
		b.Provider.Raw = hideKeysInJSON(b.Provider.Raw, keys)
	}
	m.Blocks = hideSplitKeys(m.Blocks, keys)
	return m
}

func HideKeysInWebCall(c conversation.WebCall, keys []string) conversation.WebCall {
	c.Target, c.Error = HideKeysInProse(c.Target, keys), HideKeysInProse(c.Error, keys)
	return c
}

func hideKeysInJSON(data []byte, keys []string) []byte {
	if len(data) == 0 {
		return data
	}
	text := string(data)
	for _, key := range KeysInProse(keys) {
		if !mayHoldInJSON(text, key) {
			continue
		}
		text = jsonSpellings(key).ReplaceAllStringFunc(text, func(found string) string {
			if found == jsonBackslash {
				return found
			}
			return HiddenKey
		})
	}
	return []byte(text)
}

func mayHoldInJSON(text, key string) bool {
	escaped := strings.Contains(text, `\u`) || strings.ContainsAny(key, jsonEscapable) && strings.Contains(text, `\`)
	return escaped || strings.Contains(text, key) || strings.ContainsRune(key, utf8.RuneError)
}

func HideKeysInAPIText(text string, keys []string) string {
	return string(hideKeysInJSON([]byte(text), keys))
}

func jsonSpellings(key string) *regexp.Regexp {
	var pattern strings.Builder
	for _, r := range key {
		plain := regexp.QuoteMeta(string(r))
		fmt.Fprintf(&pattern, `(?:\\u(?i:%04x)`, r)
		if strings.ContainsRune(jsonEscapable, r) {
			fmt.Fprintf(&pattern, `|\\%s`, plain)
		}
		fmt.Fprintf(&pattern, `|%s)`, plain)
	}
	pattern.WriteString("|")
	pattern.WriteString(regexp.QuoteMeta(jsonBackslash))
	return regexp.MustCompile(pattern.String())
}

func hideSplitKeys(blocks []conversation.Block, keys []string) []conversation.Block {
	var joined strings.Builder
	for _, b := range blocks {
		joined.WriteString(b.Text)
	}
	hidden := HideKeysInProse(joined.String(), keys)
	if hidden == joined.String() {
		return blocks
	}
	others := slices.DeleteFunc(blocks, func(b conversation.Block) bool { return b.Kind == conversation.BlockText })
	return append([]conversation.Block{{Kind: conversation.BlockText, Text: hidden}}, others...)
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
	p.ByUser = slices.Clone(p.ByUser)
	for i := range p.ByUser {
		p.ByUser[i] = HideKeysInProse(p.ByUser[i], keys)
	}
	p.Images = slices.Clone(p.Images)
	for i := range p.Images {
		p.Images[i].Name = HideKeysInProse(p.Images[i].Name, keys)
		p.Images[i].Path = HideKeysInProse(p.Images[i].Path, keys)
	}
	return p, notice
}

func (p Prompt) Shown() string {
	if p.Typed != "" {
		return p.Typed
	}
	return p.Text
}
