package responses

import (
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	notFound       = "not_found"
	inFlightBudget = "openrouter_in_flight_budget"
)

func serverFailure(e apiError) (domain.ErrorKind, bool) {
	if e.Metadata.value.LimitSource.value == inFlightBudget {
		return domain.ErrorRateLimit, true
	}
	if e.Type == notFound {
		return domain.ErrorNotFound, true
	}
	kind, named := kindsByType[string(e.Type)]
	return kind, named
}

var kindsByType = map[string]domain.ErrorKind{
	"authentication":                 domain.ErrorAuthentication,
	"permission_denied":              domain.ErrorPermission,
	"payment_required":               domain.ErrorBilling,
	"context_length_exceeded":        domain.ErrorContextOverflow,
	"payload_too_large":              domain.ErrorTooLarge,
	"rate_limit_exceeded":            domain.ErrorRateLimit,
	"provider_overloaded":            domain.ErrorOverloaded,
	"provider_unavailable":           domain.ErrorServer,
	"timeout":                        domain.ErrorServer,
	"server":                         domain.ErrorServer,
	"unmapped":                       domain.ErrorServer,
	"exceed_context_size_error":      domain.ErrorContextOverflow,
	notFound:                         domain.ErrorModelUnavailable,
	"quota_for_entity_exceeded":      domain.ErrorBilling,
	"customer_verification_required": domain.ErrorPermission,
	"no_zdr_providers_available":     domain.ErrorPermission,
	"invalid_request":                domain.ErrorInvalidRequest,
	"invalid_prompt":                 domain.ErrorInvalidRequest,
	"unprocessable":                  domain.ErrorInvalidRequest,
	"content_policy_violation":       domain.ErrorPermission,
	"refusal":                        domain.ErrorPermission,
	"invalid_image":                  domain.ErrorInvalidRequest,
	"image_too_large":                domain.ErrorInvalidRequest,
	"image_too_small":                domain.ErrorInvalidRequest,
	"unsupported_image_format":       domain.ErrorInvalidRequest,
}
