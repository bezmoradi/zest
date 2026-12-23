package anthropic

import (
	"encoding/json/v2"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	maxErrorBody  = 64 << 10
	promptTooLong = "prompt is too long"
	thinkingBound = "the block is bound to a different conversation"
)

type apiErrorBody struct {
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Details struct {
			ErrorCode string `json:"error_code"`
		} `json:"details"`
	} `json:"error"`
	RequestID string `json:"request_id"`
}

var kindsByType = map[string]domain.ErrorKind{
	"invalid_request_error": domain.ErrorInvalidRequest,
	"authentication_error":  domain.ErrorAuthentication,
	"billing_error":         domain.ErrorBilling,
	"permission_error":      domain.ErrorPermission,
	"not_found_error":       domain.ErrorNotFound,
	"request_too_large":     domain.ErrorTooLarge,
	"rate_limit_error":      domain.ErrorRateLimit,
	"api_error":             domain.ErrorServer,
	"timeout_error":         domain.ErrorServer,
	"overloaded_error":      domain.ErrorOverloaded,
	"conflict_error":        domain.ErrorConflict,
}

var kindsByStatus = map[int]domain.ErrorKind{
	http.StatusBadRequest:            domain.ErrorInvalidRequest,
	http.StatusUnauthorized:          domain.ErrorAuthentication,
	http.StatusPaymentRequired:       domain.ErrorBilling,
	http.StatusForbidden:             domain.ErrorPermission,
	http.StatusNotFound:              domain.ErrorNotFound,
	http.StatusRequestTimeout:        domain.ErrorServer,
	http.StatusConflict:              domain.ErrorConflict,
	http.StatusRequestEntityTooLarge: domain.ErrorTooLarge,
	http.StatusTooManyRequests:       domain.ErrorRateLimit,
	529:                              domain.ErrorOverloaded,
}

func kindForType(errType string, fallback domain.ErrorKind) domain.ErrorKind {
	if k, ok := kindsByType[errType]; ok {
		return k
	}
	return fallback
}

func statusKind(status int, errType string) domain.ErrorKind {
	if k, ok := kindsByStatus[status]; ok {
		return k
	}
	if status >= 500 {
		return domain.ErrorServer
	}
	if status >= 400 {
		return kindForType(errType, domain.ErrorInvalidRequest)
	}
	return domain.ErrorMalformedStream
}

type apiKey interface {
	Reveal() string
	Redact(text string) string
	String() string
}

func (a *Adapter) keysBeside(key apiKey) wire.KeyHider {
	return wire.NewKeyHider(func(text string) string { return a.hideKeys(key.Redact(text)) }, key.String())
}

func (a *Adapter) statusFailure(res *http.Response, model, requestID string, hidden wire.KeyHider) attemptResult {
	raw, readErr := wire.ReadBody(res.Body, maxErrorBody)
	var body apiErrorBody
	var bodyNote string
	switch {
	case readErr != nil:
		bodyNote = fmt.Sprintf(" (reading the error body failed: %v)", readErr)
	case len(raw) > 0:
		if err := json.Unmarshal(raw, &body); err != nil || (body.Error.Type == "" && body.Error.Message == "") {
			bodyNote = wire.ForeignBodyNote(raw, hidden, a.sanitizer.Sanitize)
		}
	}
	if requestID == "" {
		requestID = hidden.ServerID(body.RequestID)
	}
	status := res.StatusCode
	pe := &domain.ProviderError{
		Kind:           statusKind(status, body.Error.Type),
		Status:         status,
		RequestID:      requestID,
		Message:        body.Error.Message,
		CustomEndpoint: a.custom,
	}
	if pe.Message == "" {
		pe.Message = http.StatusText(status) + bodyNote
	}
	if status < 400 {
		pe.Message = wire.UnexpectedStatus(res, hidden, a.sanitizer.Sanitize)
	}
	retry := status == http.StatusRequestTimeout || status == http.StatusConflict || status == http.StatusTooManyRequests || status >= 500
	switch res.Header.Get("x-should-retry") {
	case "true":
		retry = true
	case "false":
		retry = false
	}
	if status == http.StatusBadRequest && strings.HasPrefix(strings.ToLower(body.Error.Message), promptTooLong) {
		pe.Kind = domain.ErrorContextOverflow
	}
	if status == http.StatusBadRequest && strings.Contains(strings.ToLower(body.Error.Message), thinkingBound) {
		pe.Kind = domain.ErrorThinkingRefused
	}
	if status == http.StatusBadRequest && strings.Contains(strings.ToLower(body.Error.Message), betaToolChanges) {
		pe.Kind = domain.ErrorToolChangeRefused
	}
	if pe.Kind == domain.ErrorNotFound && wire.NamesModel(body.Error.Message, model) {
		pe.Kind = domain.ErrorModelUnavailable
	}
	if problem := refusedModel(status, body.Error.Message, model); problem != "" {
		pe.Kind, pe.Message = domain.ErrorModelUnavailable, problem
	}
	switch {
	case (status == http.StatusBadRequest || pe.Kind == domain.ErrorBilling) && wire.SaysCreditTooLow(body.Error.Message):
		pe.Kind, pe.Message = domain.ErrorBilling, wire.CreditTooLow+whereToAddCredits
	case pe.Kind == domain.ErrorBilling:
		pe.Message = wire.BillingProblem(pe.Message)
	}
	if isSpendLimit(body) {
		pe.Kind = domain.ErrorSpendLimit
		retry = false
	}
	return attemptResult{err: pe, errorCode: body.Error.Details.ErrorCode, retry: retry, wait: wire.RetryAfter(res.Header)}
}

func isSpendLimit(body apiErrorBody) bool {
	if body.Error.Details.ErrorCode == "enforced_spend_limit_reached" {
		return true
	}
	for _, s := range []string{body.Error.Type, body.Error.Details.ErrorCode, body.Error.Message} {
		s = strings.ToLower(s)
		if strings.Contains(s, "spend_limit") || strings.Contains(s, "spend limit") {
			return true
		}
	}
	return false
}

func backoff(attempt int, hint time.Duration) time.Duration {
	if hint > 0 {
		return hint
	}
	d := minBackoff << attempt
	d -= time.Duration(rand.Float64() * 0.25 * float64(d))
	return min(max(d, minBackoff), maxBackoff)
}
