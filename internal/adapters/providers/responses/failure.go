package responses

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	contextLengthExceeded = "context_length_exceeded"
	stringAboveMaxLength  = "string_above_max_length"
	stringTooLong         = "string too long"
	insufficientQuota     = "insufficient_quota"
	modelNotFound         = "model_not_found"
	modelParam            = "model"
)

var contextWords = []string{"prompt is too long", "maximum context length", "maximum prompt length", "exceeds the available context size", "longer than the context length"}

type apiError struct {
	Message string    `json:"message"`
	Type    looseText `json:"type"`
	Code    errorCode `json:"code"`
	Param   any       `json:"param"`

	Metadata listed[struct {
		ErrorType   looseText      `json:"error_type"`
		LimitSource listed[string] `json:"limit_source"`
	}] `json:"metadata"`
	Window count `json:"n_ctx"`
}

type looseText string

func (t *looseText) UnmarshalJSON(raw []byte) error {
	var text listed[string]
	err := text.UnmarshalJSON(raw)
	*t = looseText(text.value)
	return err
}

type errorCode string

func (c *errorCode) UnmarshalJSON(raw []byte) error {
	if jsontext.Value(raw).Kind() == '0' {
		*c = errorCode(raw)
		return nil
	}
	var code string
	if err := json.Unmarshal(raw, &code); err != nil {
		return err
	}
	*c = errorCode(code)
	return nil
}

func readFailure(raw []byte) (apiError, bool) {
	var body struct {
		Error  jsontext.Value `json:"error"`
		Code   errorCode      `json:"code"`
		Type   looseText      `json:"error_type"`
		Detail jsontext.Value `json:"detail"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return apiError{}, false
	}
	var e apiError
	if len(body.Error) == 0 && len(body.Detail) > 0 {
		e.Message = detailText(body.Detail)
		return e, e.Message != ""
	}
	if len(body.Error) == 0 {
		return e, json.Unmarshal(raw, &e) == nil && e.Message != ""
	}
	if body.Error.Kind() == '"' {
		e.Code = body.Code
		return e, json.Unmarshal(body.Error, &e.Message) == nil && e.Message != ""
	}
	read := json.Unmarshal(body.Error, &e) == nil && e.Message != ""
	e.Type = cmp.Or(body.Type, e.Metadata.value.ErrorType, e.Type)
	return e, read
}

func detailText(detail jsontext.Value) string {
	var text listed[string]
	if json.Unmarshal(detail, &text) == nil && text.value != "" {
		return text.value
	}
	var problems []listed[struct {
		Where   listed[[]any]  `json:"loc"`
		Message listed[string] `json:"msg"`
	}]
	if json.Unmarshal(detail, &problems) != nil {
		return ""
	}
	said := make([]string, 0, len(problems))
	for _, p := range problems {
		var where []string
		for _, part := range p.value.Where.value {
			where = append(where, fmt.Sprint(part))
		}
		said = append(said, strings.Join(where, ".")+": "+p.value.Message.value)
	}
	return strings.Join(said, "; ")
}

var kindsByCode = map[errorCode]domain.ErrorKind{
	contextLengthExceeded:            domain.ErrorContextOverflow,
	stringAboveMaxLength:             domain.ErrorTooLarge,
	insufficientQuota:                domain.ErrorBilling,
	"billing_hard_limit_reached":     domain.ErrorBilling,
	"rate_limit_exceeded":            domain.ErrorRateLimit,
	"invalid_api_key":                domain.ErrorAuthentication,
	modelNotFound:                    domain.ErrorModelUnavailable,
	"invalid_prompt":                 domain.ErrorInvalidRequest,
	"invalid_image":                  domain.ErrorInvalidRequest,
	"invalid_image_format":           domain.ErrorInvalidRequest,
	"invalid_base64_image":           domain.ErrorInvalidRequest,
	"invalid_image_mode":             domain.ErrorInvalidRequest,
	"image_too_large":                domain.ErrorInvalidRequest,
	"image_too_small":                domain.ErrorInvalidRequest,
	"image_file_too_large":           domain.ErrorInvalidRequest,
	"image_parse_error":              domain.ErrorInvalidRequest,
	"image_content_policy_violation": domain.ErrorInvalidRequest,
	"unsupported_image_media_type":   domain.ErrorInvalidRequest,
	"empty_image_file":               domain.ErrorInvalidRequest,
}

func (s *Service) streamFailure(e apiError) *domain.ProviderError {
	if s.explain != nil {
		if kind, message, known := s.explain(e); known {
			return &domain.ProviderError{Kind: kind, Message: message, Own: planWords, SignIn: s.signIn != ""}
		}
	}
	e.Type = cmp.Or(e.Metadata.value.ErrorType, e.Type)
	code, message := string(e.Code), e.Message
	kind, named := s.kindOf(e)
	switch {
	case named:
	case e.passesContext():
		kind = domain.ErrorContextOverflow
	case tooLong(e):
		kind = domain.ErrorTooLarge
	default:
		kind = domain.ErrorServer
	}
	reason := strings.TrimSpace(message)
	switch {
	case reason == "" && code == "":
		reason = "no reason given"
	case reason == "":
		reason = code
	case code != "":
		reason = code + ": " + reason
	}
	return &domain.ProviderError{Kind: kind, Message: wire.InPlainWords(kind, "the stream reported an error: "+reason), SignIn: s.signIn != ""}
}

func (s *Service) kindOf(e apiError) (domain.ErrorKind, bool) {
	if s.failureKind != nil {
		if kind, named := s.failureKind(e); named {
			return kind, true
		}
	}
	if e.Type == insufficientQuota {
		return domain.ErrorBilling, true
	}
	kind, named := kindsByCode[e.Code]
	return kind, named
}

func (s *Service) cannotPay(status int, e apiError) bool {
	kind, _ := s.kindOf(e)
	return status == http.StatusPaymentRequired || kind == domain.ErrorBilling
}

func missingModel(status int, e apiError, model string) bool {
	switch {
	case e.Code == modelNotFound:
		return true
	case status != http.StatusNotFound:
		return false
	case e.Param != nil:
		return e.Param == modelParam
	}
	return wire.NamesModel(e.Message, model)
}

func tooLong(e apiError) bool {
	return e.Code == stringAboveMaxLength || strings.Contains(e.Message, stringTooLong)
}

func (e apiError) passesContext() bool {
	message := strings.ToLower(e.Message)
	return e.Code == contextLengthExceeded || slices.ContainsFunc(contextWords, func(words string) bool { return strings.Contains(message, words) })
}

func notAllowed(withKey bool) string {
	if withKey {
		return "the server doesn't allow this request with the API key Zest sent"
	}
	return "the server doesn't allow this request without an API key"
}

func (a *Adapter) statusError(res *http.Response, model, requestID string, hidden wire.KeyHider) attemptResult {
	raw, readErr := wire.ReadBody(res.Body, wire.MaxErrorBytes)
	refusal, read := readFailure(raw)
	status := res.StatusCode
	message := http.StatusText(status)
	switch {
	case readErr != nil:
		message += fmt.Sprintf(" (reading the error body failed: %v)", readErr)
	case read:
		message = refusal.Message
	case len(raw) > 0:
		message += wire.ForeignBodyNote(raw, hidden, a.sanitizer.Sanitize)
	}
	pe := &domain.ProviderError{Status: status, RequestID: requestID, Message: message, CustomEndpoint: a.custom, ForeignBody: !read, SignIn: a.service.signIn != ""}
	retry := false
	if a.service.explain != nil {
		if kind, message, known := a.service.explain(refusal); known {
			pe.Kind, pe.Message, pe.Own = kind, message, planWords
			return attemptResult{err: pe, retry: pe.Unavailable(), wait: wire.RetryAfter(res.Header)}
		}
	}
	kind, named := domain.ErrorKind(0), false
	if a.service.failureKind != nil {
		kind, named = a.service.failureKind(refusal)
	}
	if kind == domain.ErrorNotFound && missingModel(status, refusal, model) {
		kind = domain.ErrorModelUnavailable
	}
	if refusal.Window > 0 {
		a.loaded.learn(map[string]loadedSize{model: {window: int64(refusal.Window)}})
	}
	ownForbids := status == http.StatusForbidden && a.service.ownServer
	switch {
	case status < 400:
		pe.Kind, pe.Message = domain.ErrorMalformedStream, wire.UnexpectedStatus(res, hidden, a.sanitizer.Sanitize)
	case status == http.StatusUnauthorized && a.service.signIn != "":
		pe.Kind, pe.Message, pe.Own = domain.ErrorAuthentication, a.service.signIn, []string{a.service.signIn}
	case status == http.StatusUnauthorized && !hidden.HasKey():
		pe.Kind, pe.Message = domain.ErrorAuthentication, "the server asks for an API key, and Zest has none for it"
	case status == http.StatusUnauthorized:
		pe.Kind, pe.Message = domain.ErrorAuthentication, wire.RefusedKey
	case named && kind == domain.ErrorAuthentication && !ownForbids:
		pe.Kind, pe.Message = kind, wire.RefusedKey
	case named && kind != domain.ErrorBilling && (!ownForbids || kind != domain.ErrorAuthentication && kind != domain.ErrorPermission):
		pe.Kind = kind
		retry = pe.Unavailable()
	case (status == http.StatusBadRequest || a.service.cannotPay(status, refusal)) && wire.SaysCreditTooLow(refusal.Message):
		pe.Kind, pe.Message = domain.ErrorBilling, wire.CreditTooLow
	case a.service.cannotPay(status, refusal):
		pe.Kind, pe.Message = domain.ErrorBilling, wire.InPlainWords(domain.ErrorBilling, message)
	case missingModel(status, refusal, model):
		pe.Kind = domain.ErrorModelUnavailable
	case ownForbids:
		pe.Kind, pe.Message = domain.ErrorAuthentication, notAllowed(hidden.HasKey())+": "+message
	case status == http.StatusForbidden:
		pe.Kind = domain.ErrorPermission
	case status == http.StatusNotFound:
		pe.Kind = domain.ErrorNotFound
	case status == http.StatusRequestEntityTooLarge:
		pe.Kind = domain.ErrorTooLarge
	case refusal.passesContext():
		pe.Kind = domain.ErrorContextOverflow
	case status == http.StatusBadRequest && tooLong(refusal):
		pe.Kind = domain.ErrorTooLarge
	case status == http.StatusTooManyRequests:
		pe.Kind, retry = domain.ErrorRateLimit, true
	case status == http.StatusConflict:
		pe.Kind, retry = domain.ErrorConflict, true
	case status == http.StatusRequestTimeout || status >= 500:
		pe.Kind, retry = domain.ErrorServer, status != http.StatusNotImplemented
	default:
		pe.Kind = domain.ErrorInvalidRequest
	}
	pe.NoKey = pe.Kind == domain.ErrorAuthentication && !hidden.HasKey()
	if read && pe.Message == refusal.Message {
		pe.Message = wire.InPlainWords(pe.Kind, pe.Message)
	}
	return attemptResult{err: pe, retry: wire.ShouldRetry(res.Header, retry), wait: wire.RetryAfter(res.Header)}
}
