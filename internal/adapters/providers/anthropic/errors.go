package anthropic

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	maxErrorBody  = 64 << 10
	promptTooLong = "prompt is too long"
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
}

var kindsByStatus = map[int]domain.ErrorKind{
	http.StatusBadRequest:            domain.ErrorInvalidRequest,
	http.StatusUnauthorized:          domain.ErrorAuthentication,
	http.StatusPaymentRequired:       domain.ErrorBilling,
	http.StatusForbidden:             domain.ErrorPermission,
	http.StatusNotFound:              domain.ErrorNotFound,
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
	return kindForType(errType, domain.ErrorServer)
}

func statusFailure(res *http.Response, requestID string) attemptResult {
	raw, readErr := io.ReadAll(io.LimitReader(res.Body, maxErrorBody))
	var body apiErrorBody
	var bodyNote string
	switch {
	case readErr != nil:
		bodyNote = fmt.Sprintf(" (reading the error body failed: %v)", readErr)
	case len(raw) > 0:
		if err := json.Unmarshal(raw, &body); err != nil {
			bodyNote = " (the body isn't the API's error format)"
		}
	}
	if requestID == "" {
		requestID = body.RequestID
	}
	status := res.StatusCode
	pe := &domain.ProviderError{
		Kind:      statusKind(status, body.Error.Type),
		Status:    status,
		RequestID: requestID,
		Message:   body.Error.Message,
	}
	if pe.Message == "" {
		pe.Message = http.StatusText(status) + bodyNote
	}
	if status >= 300 && status < 400 {
		pe.Message = "the API answered with a redirect, which Zest doesn't follow"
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
	if isSpendLimit(body) {
		pe.Kind = domain.ErrorSpendLimit
		retry = false
	}
	return attemptResult{err: pe, errorCode: body.Error.Details.ErrorCode, retry: retry, wait: retryAfter(res.Header)}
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

func retryAfter(h http.Header) time.Duration {
	if ms, err := strconv.ParseFloat(h.Get("retry-after-ms"), 64); err == nil && ms > 0 {
		return time.Duration(ms * float64(time.Millisecond))
	}
	v := h.Get("retry-after")
	if v == "" {
		return 0
	}
	if secs, err := strconv.ParseFloat(v, 64); err == nil && secs > 0 {
		return time.Duration(secs * float64(time.Second))
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}

func backoff(attempt int, hint time.Duration) time.Duration {
	if hint > 0 {
		return hint
	}
	d := minBackoff << attempt
	d -= time.Duration(rand.Float64() * 0.25 * float64(d))
	return min(max(d, minBackoff), maxBackoff)
}
