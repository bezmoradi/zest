package domain

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
)

const (
	ServerTestTokens = 64

	serverTestPrompt = "This is a test of the connection. Answer with the word ready."
)

var ErrNoServerFormat = errors.New("the server doesn't speak a format Zest knows")

type ServerTest struct {
	Format string
	Window int64
	Usage  Usage
}

type testVerdict int

const (
	formatSpoken testVerdict = iota + 1
	formatOther
	formatWithoutTools
	testRefused
)

func ServerTestRequest(model string) Request {
	return Request{
		Model:           model,
		MaxOutputTokens: ServerTestTokens,
		Messages:        []Message{{Role: RoleUser, Blocks: []Block{{Kind: BlockText, Text: serverTestPrompt}}}},
		Tools:           []ToolSpec{{Name: "ready", Description: "Says that the connection works.", InputSchema: []byte(`{"type":"object","properties":{}}`)}},
	}
}

func namesOf(model string) []string {
	plain := model[strings.LastIndex(model, "/")+1:]
	untagged, _, _ := strings.Cut(plain, ":")
	return []string{model, plain, untagged}
}

func withoutName(message, name string) string {
	if name == "" {
		return message
	}
	whole := regexp.MustCompile(`(^|[^a-z0-9])` + regexp.QuoteMeta(name) + `($|[^a-z0-9])`)
	return whole.ReplaceAllString(message, "$1$2")
}

func (e *ProviderError) namesTools(model string) bool {
	switch e.Status {
	case 0, http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		message := strings.ToLower(e.Message)
		for _, name := range namesOf(strings.ToLower(model)) {
			message = withoutName(message, name)
		}
		return strings.Contains(message, "tool") || strings.Contains(message, "function call")
	}
	return false
}

func judgeTest(model string, refusal *ProviderError) testVerdict {
	switch {
	case refusal == nil:
		return formatSpoken
	case refusal.namesTools(model):
		return formatWithoutTools
	case refusal.ForeignStream:
		return formatOther
	case refusal.StreamStarted:
		return testRefused
	}
	switch refusal.Kind {
	case ErrorModelUnavailable, ErrorAuthentication, ErrorPermission, ErrorBilling, ErrorSpendLimit, ErrorRateLimit, ErrorOverloaded, ErrorContextOverflow:
		return testRefused
	}
	switch refusal.Status {
	case http.StatusOK, http.StatusBadRequest, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusUnprocessableEntity, http.StatusNotImplemented:
		return formatOther
	}
	return testRefused
}

func FindServerFormat(model string, formats []string, test func(format string) (ServerTest, *ProviderError)) (ServerTest, error) {
	var refusals []error
	withoutTools := true
	for _, format := range formats {
		spoken, refusal := test(format)
		switch judgeTest(model, refusal) {
		case formatSpoken:
			spoken.Format = format
			return spoken, nil
		case testRefused:
			return ServerTest{}, refusal
		case formatOther:
			withoutTools = false
		}
		refusals = append(refusals, OwnErrorf("%s: %w", format, refusal))
	}
	if withoutTools {
		return ServerTest{}, OwnErrorf("%s can't use tools, which Zest needs: %w", model, errors.Join(refusals...))
	}
	return ServerTest{}, OwnErrorf("%w: %w", ErrNoServerFormat, errors.Join(refusals...))
}
