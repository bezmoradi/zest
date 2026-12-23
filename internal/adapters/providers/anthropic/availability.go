package anthropic

import (
	"net/http"
	"regexp"
	"strings"
)

const (
	retentionRequired     = "must have data retention enabled"
	adaptiveNotSupported  = "adaptive thinking is not supported on this model"
	withoutRetentionModel = "claude-opus-5-5"
	creditTooLow          = "credit balance is too low"
	addCredits            = "the credit balance of the account behind this API key is too low, so nothing was answered; add credits in the Claude Console, under Plans & Billing"
)

var withoutAdaptiveThinking = regexp.MustCompile(`^claude-(3-.+|(opus|sonnet|haiku)-4(-[015])?(-[0-9]{8})?)$`)

func modelProblem(model string) string {
	if withoutAdaptiveThinking.MatchString(model) {
		return thinkingProblem(model)
	}
	return ""
}

func thinkingProblem(model string) string {
	return model + " has no adaptive thinking, which Zest always asks for"
}

func refusedModel(status int, message, model string) string {
	if status != http.StatusBadRequest {
		return ""
	}
	message = strings.ToLower(message)
	switch {
	case strings.Contains(message, retentionRequired):
		return "Anthropic keeps what is sent to " + model + " for 30 days, and your organization or workspace doesn't allow that; an admin can enable 30-day retention for a workspace, or use " + withoutRetentionModel + ", which works without it"
	case strings.Contains(message, adaptiveNotSupported):
		return thinkingProblem(model)
	}
	return ""
}
