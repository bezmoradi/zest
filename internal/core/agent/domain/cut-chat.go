package domain

import (
	"fmt"
	"unicode"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	cutWorthTelling = 2_000
	cutRequests     = 3
	cutGrowth       = 4
	cutFromStart    = 2
	cutMoreRoom     = ". Give the model more context on the server, or "
)

type CutWatch struct {
	stretch cutStretch
	seen    []countedRequest
	answers int64
	unsure  bool
}

type cutStretch struct {
	model        string
	tools        int64
	dropThinking bool
}

type countedRequest struct {
	counted int64
	sent    int64
	answers int64
}

func (w *CutWatch) Cut(server string, req conversation.Request, resp conversation.Response, newSession string) (warning string) {
	now, known := w.count(req, resp)
	if !known || w.unsure {
		return ""
	}
	if len(w.seen) == 1 {
		if now.sent < cutWorthTelling || now.counted*cutFromStart >= now.sent {
			return ""
		}
		return fmt.Sprintf("%s seems to leave out part of this chat without saying so: Zest sent at least %s tokens, and the server counted %s", server, conversation.GroupDigits(now.sent), conversation.GroupDigits(now.counted)) + cutMoreRoom + newSession
	}
	for _, before := range w.seen[:max(len(w.seen)-cutRequests+1, 0)] {
		added := now.sent - before.sent
		if added >= cutWorthTelling && (now.counted-before.counted+before.answers)*cutGrowth < added {
			return fmt.Sprintf("%s seems to leave out earlier parts of this chat without saying so: Zest added at least %s tokens, and the server's count went from %s to %s", server, conversation.GroupDigits(added), conversation.GroupDigits(before.counted), conversation.GroupDigits(now.counted)) + cutMoreRoom + newSession
		}
	}
	return ""
}

func (w CutWatch) AfterSummary(keepsMessages bool) CutWatch {
	if !keepsMessages {
		return CutWatch{}
	}
	return CutWatch{answers: w.answers}
}

func (w *CutWatch) count(req conversation.Request, resp conversation.Response) (countedRequest, bool) {
	tools := leastToolTokens(req.ToolsNow())
	if stretch := (cutStretch{model: req.Model, tools: tools, dropThinking: req.DropThinking}); stretch != w.stretch {
		*w = CutWatch{stretch: stretch, answers: w.answers, unsure: w.unsure && w.stretch.model == req.Model}
	}
	now := countedRequest{counted: resp.Usage.Tokens() - resp.Usage.OutputTokens, sent: leastTextTokens(req.System) + leastTokens(req.Messages), answers: w.answers}
	w.answers += resp.Usage.OutputTokens
	if resp.Usage.Estimated || resp.Usage.InputTokens == 0 {
		return countedRequest{}, false
	}
	if last := len(w.seen) - 1; last >= 0 {
		w.unsure = w.unsure || (now.counted+w.seen[last].answers)*cutFromStart < w.seen[last].counted
	}
	w.seen = append(w.seen, now)
	return now, true
}

func leastTokens(messages []conversation.Message) int64 {
	var tokens int64
	for _, m := range messages {
		for _, b := range m.Blocks {
			switch b.Kind {
			case conversation.BlockText:
				if m.Role == conversation.RoleUser {
					tokens += leastTextTokens(b.Text)
				}
			case conversation.BlockToolCall:
				tokens += leastTextTokens(string(b.ToolCall.Input))
			case conversation.BlockToolResult:
				tokens += leastTextTokens(b.ToolResult.Content)
			}
		}
	}
	return tokens
}

func leastToolTokens(tools []conversation.ToolSpec) int64 {
	var tokens int64
	for _, t := range tools {
		tokens += leastTextTokens(t.Name) + leastTextTokens(t.Description) + leastTextTokens(string(t.InputSchema))
	}
	return tokens
}

func leastTextTokens(text string) int64 {
	var told int64
	last := unicode.ReplacementChar
	for _, r := range text {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
			r = ' '
		}
		if r != last {
			told++
		}
		last = r
	}
	return told / charsPerToken
}
