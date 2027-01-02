package anthropic

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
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

func (a *Adapter) statusFailure(res *http.Response, model, requestID string, hidden wire.KeyHider) attemptResult {
	raw, readErr := wire.ReadBody(res.Body, wire.MaxErrorBytes)
	var body apiErrorBody
	var bodyNote string
	foreign := true
	switch {
	case readErr != nil:
		bodyNote = fmt.Sprintf(" (reading the error body failed: %v)", readErr)
	case len(raw) > 0:
		if err := json.Unmarshal(raw, &body); err != nil || (body.Error.Type == "" && body.Error.Message == "") {
			bodyNote = wire.ForeignBodyNote(raw, hidden, a.sanitizer.Sanitize)
		} else {
			foreign = false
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
		ForeignBody:    foreign,
	}
	if pe.Message == "" {
		pe.Message = http.StatusText(status) + bodyNote
	}
	if status < 400 {
		pe.Message = wire.UnexpectedStatus(res, hidden, a.sanitizer.Sanitize)
	}
	retry := wire.ShouldRetry(res.Header, status == http.StatusRequestTimeout || status == http.StatusConflict || status == http.StatusTooManyRequests || status >= 500)
	if status == http.StatusBadRequest && strings.HasPrefix(strings.ToLower(body.Error.Message), promptTooLong) {
		pe.Kind = domain.ErrorContextOverflow
	}
	if refusedRequest(pe) && strings.Contains(strings.ToLower(body.Error.Message), thinkingBound) {
		pe.Kind = domain.ErrorThinkingRefused
	}
	if refusedRequest(pe) && strings.Contains(strings.ToLower(body.Error.Message), betaToolChanges) {
		pe.Kind = domain.ErrorToolChangeRefused
	}
	if pe.Kind == domain.ErrorNotFound && wire.NamesModel(body.Error.Message, model) {
		pe.Kind = domain.ErrorModelUnavailable
	}
	if problem := refusedModel(status, body.Error.Message, model); problem != "" {
		pe.Kind, pe.Message = domain.ErrorModelUnavailable, problem
	}
	switch {
	case saysSpendLimit(body.Error.Type, body.Error.Details.ErrorCode, body.Error.Message):
		pe.Kind, pe.Message, retry = domain.ErrorSpendLimit, wire.InPlainWords(domain.ErrorSpendLimit, pe.Message), false
	case (status == http.StatusBadRequest || pe.Kind == domain.ErrorBilling) && wire.SaysCreditTooLow(body.Error.Message):
		pe.Kind, pe.Message = domain.ErrorBilling, wire.CreditTooLow+whereToAddCredits
	case !foreign || pe.Kind == domain.ErrorBilling:
		pe.Message = wire.InPlainWords(pe.Kind, pe.Message)
	}
	return attemptResult{err: pe, errorCode: body.Error.Details.ErrorCode, retry: retry, wait: wire.RetryAfter(res.Header)}
}

func saysSpendLimit(texts ...string) bool {
	for _, s := range texts {
		s = strings.ToLower(s)
		if strings.Contains(s, "spend_limit") || strings.Contains(s, "spend limit") {
			return true
		}
	}
	return false
}
