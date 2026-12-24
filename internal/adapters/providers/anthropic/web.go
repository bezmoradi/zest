package anthropic

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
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

func (*Adapter) WebTools() []string {
	return webToolNames()
}

func webToolNames() []string {
	return []string{webSearchName, webFetchName}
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
	clean func(text string) string
}

func (t *webTracker) see(raw []byte) (domain.WebCall, bool, error) {
	var kind struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &kind); err != nil {
		return domain.WebCall{}, false, fmt.Errorf("a block's type can't be decoded: %s", wire.JSONProblem(err))
	}
	webKind, isResult := webResultKinds[kind.Type]
	if kind.Type != serverToolUseBlock && !isResult {
		return domain.WebCall{}, false, nil
	}
	var head struct {
		Type      string         `json:"type"`
		ID        string         `json:"id"`
		Name      string         `json:"name"`
		Input     jsontext.Value `json:"input"`
		ToolUseID string         `json:"tool_use_id"`
		Content   jsontext.Value `json:"content"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return domain.WebCall{}, false, fmt.Errorf("a %s block can't be decoded: %s", kind.Type, wire.JSONProblem(err))
	}
	if !isResult {
		c := serverCall{name: head.Name}
		if len(head.Input) > 0 {
			if err := json.Unmarshal(head.Input, &c.input); err != nil {
				return domain.WebCall{}, false, fmt.Errorf("a %s block's input can't be decoded: %s", serverToolUseBlock, wire.JSONProblem(err))
			}
		}
		if t.calls == nil {
			t.calls = map[string]serverCall{}
		}
		t.calls[head.ID] = c
		return domain.WebCall{}, false, nil
	}
	c := t.calls[head.ToolUseID]
	call := domain.WebCall{ID: head.ToolUseID, Kind: webKind, Target: c.input.Query}
	if webKind == domain.WebFetch {
		call.Target = c.input.URL
	}
	if bytes.HasPrefix(bytes.TrimSpace(head.Content), []byte("{")) {
		var failure struct {
			ErrorCode string `json:"error_code"`
		}
		if err := json.Unmarshal(head.Content, &failure); err != nil {
			return domain.WebCall{}, false, fmt.Errorf("a %s block's content can't be decoded: %s", kind.Type, wire.JSONProblem(err))
		}
		call.Error = t.clean(failure.ErrorCode)
	}
	if webKind == domain.WebSearch && call.Error == "" {
		call.CostMicroUSD = webSearchMicroUSD
	}
	t.done = append(t.done, call)
	return call, true, nil
}

func (t *webTracker) resume(messages []domain.Message) error {
	for _, b := range unansweredCalls(view(messages)) {
		if _, _, err := t.see(b.Provider.Raw); err != nil {
			return err
		}
	}
	return nil
}

func (t *webTracker) cost() int64 {
	var total int64
	for _, c := range t.done {
		total += c.CostMicroUSD
	}
	return total
}
