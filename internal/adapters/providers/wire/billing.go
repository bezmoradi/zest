package wire

import "strings"

const (
	CreditTooLow = "the credit balance of the account behind this API key is too low, so nothing was answered; add credits"

	creditSentence = "credit balance is too low"
	cannotPay      = "the account behind this API key can't pay for this request; check its plan and billing: "
)

func SaysCreditTooLow(message string) bool {
	return strings.Contains(strings.ToLower(message), creditSentence)
}

func BillingProblem(said string) string {
	return cannotPay + said
}
