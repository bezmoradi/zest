package gemini

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	keyInvalidReason    = "API_KEY_INVALID"
	failedPrecondition  = "failed_precondition"
	quotaExceeded       = "quota_exceeded"
	modelNotFound       = "model_not_found"
	tooManyToolCalls    = "too_many_tool_calls"
	missingSignature    = "missing_thought_signature"
	keyRefused          = "the API refused the API key"
	statusClientClosed  = 499
	inputTokenCount     = "input token count"
	exceedsMaximum      = "exceeds the maximum"
	supportsOnlyUpTo    = "only supports up to"
	billingWord         = "billing"
	signatureWords      = "thought signature"
	signatureIdentifier = "thought_signature"
)

var (
	refusalCodes   = []string{"safety", "prohibited_content", "blocklist", "spii", "content_blocked", "recitation", "language"}
	malformedCodes = []string{"malformed_function_call", "malformed_tool_call", "unexpected_tool_call"}
)

var statusOfCode = map[string]int{
	"invalid_request":     http.StatusBadRequest,
	"invalid_argument":    http.StatusBadRequest,
	"parameter_unknown":   http.StatusBadRequest,
	failedPrecondition:    http.StatusBadRequest,
	tooManyToolCalls:      http.StatusBadRequest,
	missingSignature:      http.StatusBadRequest,
	"authentication":      http.StatusUnauthorized,
	"unauthenticated":     http.StatusUnauthorized,
	"payment_required":    http.StatusPaymentRequired,
	"permission_denied":   http.StatusForbidden,
	"not_found":           http.StatusNotFound,
	modelNotFound:         http.StatusNotFound,
	"aborted":             http.StatusConflict,
	"already_exists":      http.StatusConflict,
	"rate_limit_exceeded": http.StatusTooManyRequests,
	"too_many_requests":   http.StatusTooManyRequests,
	"resource_exhausted":  http.StatusTooManyRequests,
	quotaExceeded:         http.StatusTooManyRequests,
	"cancelled":           statusClientClosed,
	"api_error":           http.StatusInternalServerError,
	"internal":            http.StatusInternalServerError,
	"service_unavailable": http.StatusServiceUnavailable,
	"unavailable":         http.StatusServiceUnavailable,
	"deadline_exceeded":   http.StatusGatewayTimeout,
	"gateway_timeout":     http.StatusGatewayTimeout,
}

type apiError struct {
	Message string           `json:"message"`
	Code    jsontext.Value   `json:"code"`
	Status  string           `json:"status"`
	Details []jsontext.Value `json:"details"`
}

type errorDetail struct {
	Reason     string `json:"reason"`
	RetryDelay string `json:"retryDelay"`
}

type failure struct {
	status  int
	code    string
	message string
	reason  string
	wait    time.Duration
}

func (e apiError) failure(status int) failure {
	f := failure{status: status, message: strings.TrimSpace(e.Message)}
	number := 0
	if json.Unmarshal(e.Code, &f.code) != nil {
		f.code = strings.ToLower(e.Status)
		if json.Unmarshal(e.Code, &number) != nil {
			number = 0
		}
	}
	if f.status == 0 {
		f.status = cmp.Or(statusOfCode[f.code], number)
	}
	if f.status < http.StatusBadRequest {
		f.status = http.StatusInternalServerError
	}
	for _, raw := range e.Details {
		var detail errorDetail
		if json.Unmarshal(raw, &detail) != nil {
			continue
		}
		if detail.Reason != "" {
			f.reason = detail.Reason
		}
		if wait, err := time.ParseDuration(detail.RetryDelay); err == nil {
			f.wait = max(wait, 0)
		}
	}
	return f
}

func (f failure) refused() bool {
	return slices.Contains(refusalCodes, f.code)
}

func (f failure) malformed() bool {
	return slices.Contains(malformedCodes, f.code)
}

func (f failure) said() string {
	switch {
	case f.message == "" && f.code == "":
		return "no reason given"
	case f.message == "":
		return f.code
	case f.code == "":
		return f.message
	}
	return f.code + ": " + f.message
}

func (f failure) kind(model string) (kind domain.ErrorKind, retry bool) {
	message := strings.ToLower(f.message)
	switch {
	case f.reason == keyInvalidReason, f.status == http.StatusUnauthorized:
		return domain.ErrorAuthentication, false
	case f.code == missingSignature, strings.Contains(message, signatureWords), strings.Contains(message, signatureIdentifier):
		return domain.ErrorThinkingRefused, false
	case f.status == http.StatusPaymentRequired, wire.SaysCreditTooLow(message), f.code == failedPrecondition && strings.Contains(message, billingWord):
		return domain.ErrorBilling, false
	case strings.Contains(message, inputTokenCount) && (strings.Contains(message, exceedsMaximum) || strings.Contains(message, supportsOnlyUpTo)):
		return domain.ErrorContextOverflow, false
	}
	switch f.status {
	case http.StatusForbidden:
		return domain.ErrorPermission, false
	case http.StatusNotFound:
		if f.code == modelNotFound || wire.NamesModel(f.message, model) {
			return domain.ErrorModelUnavailable, false
		}
		return domain.ErrorNotFound, false
	case http.StatusConflict:
		return domain.ErrorConflict, true
	case http.StatusRequestEntityTooLarge:
		return domain.ErrorTooLarge, false
	case http.StatusTooManyRequests:
		return domain.ErrorRateLimit, f.code != quotaExceeded
	case statusClientClosed:
		return domain.ErrorServer, false
	case http.StatusRequestTimeout:
		return domain.ErrorServer, true
	}
	if f.status >= http.StatusInternalServerError {
		return domain.ErrorServer, true
	}
	return domain.ErrorInvalidRequest, false
}

func (f failure) inStream(model string) *domain.ProviderError {
	kind, _ := f.kind(model)
	said := "the stream reported an error: " + f.said()
	switch kind {
	case domain.ErrorAuthentication:
		said = keyRefused
	case domain.ErrorBilling:
		said = wire.BillingProblem(said)
	}
	return &domain.ProviderError{Kind: kind, Message: said}
}

func readError(body []byte) (apiError, bool) {
	type envelope struct {
		Error *apiError `json:"error"`
	}
	body = bytes.TrimSpace(body)
	var one envelope
	if json.Unmarshal(body, &one) == nil && one.Error != nil {
		return *one.Error, true
	}
	var list []envelope
	if json.Unmarshal(body, &list) == nil && len(list) > 0 && list[0].Error != nil {
		return *list[0].Error, true
	}
	for line := range bytes.Lines(body) {
		data, isData := bytes.CutPrefix(line, []byte(wire.DataPrefix))
		if isData && json.Unmarshal(bytes.TrimSpace(data), &one) == nil && one.Error != nil {
			return *one.Error, true
		}
	}
	return apiError{}, false
}
