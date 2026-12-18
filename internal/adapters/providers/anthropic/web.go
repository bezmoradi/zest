package anthropic

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	webSearchName      = "web_search"
	webFetchName       = "web_fetch"
	webSearchMicroUSD  = 10_000
	serverToolUseBlock = "server_tool_use"
)

type webSearchTool struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type urlSource struct {
	Type string `json:"type"`
}

type urlSources struct {
	ClientToolResults urlSource `json:"client_tool_results"`
}

type webFetchTool struct {
	Type       string     `json:"type"`
	Name       string     `json:"name"`
	URLSources urlSources `json:"url_sources"`
}

func webTools() []any {
	return []any{
		webSearchTool{Type: "web_search_20250305", Name: webSearchName},
		webFetchTool{Type: "web_fetch_20250910", Name: webFetchName, URLSources: urlSources{ClientToolResults: urlSource{Type: "none"}}},
	}
}

var webResultKinds = map[string]domain.WebKind{
	"web_search_tool_result": domain.WebSearch,
	"web_fetch_tool_result":  domain.WebFetch,
}

type serverCall struct {
	name  string
	input struct {
		Query string `json:"query"`
		URL   string `json:"url"`
	}
}

type webTracker struct {
	calls map[string]serverCall
	done  []domain.WebCall
}

func (t *webTracker) see(raw []byte) (domain.WebCall, bool) {
	var head struct {
		Type      string         `json:"type"`
		ID        string         `json:"id"`
		Name      string         `json:"name"`
		Input     jsontext.Value `json:"input"`
		ToolUseID string         `json:"tool_use_id"`
		Content   jsontext.Value `json:"content"`
	}
	if json.Unmarshal(raw, &head) != nil {
		return domain.WebCall{}, false
	}
	if head.Type == serverToolUseBlock {
		c := serverCall{name: head.Name}
		if len(head.Input) > 0 && json.Unmarshal(head.Input, &c.input) != nil {
			return domain.WebCall{}, false
		}
		if t.calls == nil {
			t.calls = map[string]serverCall{}
		}
		t.calls[head.ID] = c
		return domain.WebCall{}, false
	}
	kind, ok := webResultKinds[head.Type]
	if !ok {
		return domain.WebCall{}, false
	}
	c := t.calls[head.ToolUseID]
	call := domain.WebCall{ID: head.ToolUseID, Kind: kind, Target: c.input.Query}
	if kind == domain.WebFetch {
		call.Target = c.input.URL
	}
	var failure struct {
		ErrorCode string `json:"error_code"`
	}
	if bytes.HasPrefix(bytes.TrimSpace(head.Content), []byte("{")) && json.Unmarshal(head.Content, &failure) == nil && failure.ErrorCode != "" {
		call.Error = failure.ErrorCode
	}
	if kind == domain.WebSearch && call.Error == "" {
		call.CostMicroUSD = webSearchMicroUSD
	}
	t.done = append(t.done, call)
	return call, true
}

func (t *webTracker) cost() int64 {
	var total int64
	for _, c := range t.done {
		total += c.CostMicroUSD
	}
	return total
}
