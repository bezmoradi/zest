package wire

import (
	"strings"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	CreditTooLow = "the credit balance of the account behind this API key is too low, so nothing was answered; add credits"

	RefusedKey = "the API refused the API key"

	creditSentence = "credit balance is too low"
)

var causes = map[domain.ErrorKind]string{
	domain.ErrorAuthentication: RefusedKey,
	domain.ErrorBilling:        "the account behind this API key can't pay for this request; check its plan and billing",
	domain.ErrorPermission:     "the account behind this API key isn't allowed to do this; check its access at the provider",
	domain.ErrorRateLimit:      "you reached the provider's rate limit; wait a while before you try again",
	domain.ErrorSpendLimit:     "you reached a spending limit of your account; raise it at the provider, or wait until it starts over",
	domain.ErrorOverloaded:     "the provider is overloaded; try again later",
}

func SaysCreditTooLow(message string) bool {
	return strings.Contains(strings.ToLower(message), creditSentence)
}

func InPlainWords(kind domain.ErrorKind, said string) string {
	cause, known := causes[kind]
	switch {
	case !known:
		return said
	case said == "":
		return cause
	}
	return cause + ": " + said
}
