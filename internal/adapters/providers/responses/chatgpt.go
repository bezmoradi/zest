package responses

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	PlanName     = "ChatGPT plan"
	PlanUsageURL = "https://chatgpt.com/settings/usage"

	planCode     = "subscription_sharing_"
	planListed   = "list"
	planSignIn   = "ChatGPT didn't accept Zest's sign-in: `zest key login` signs in again"
	planUsedUp   = "you've reached your ChatGPT plan's usage limit; see it at " + PlanUsageURL + ". Zest doesn't switch to an API key by itself: `/settings` does, under Provider"
	planNoScope  = "ChatGPT didn't let Zest use your plan: `zest key login --another-account` asks for that permission again, or use an API key"
	planTool     = "tools"
	planNoSearch = "your " + PlanName + " doesn't allow web search in Zest, so the model works without it"
)

var ChatGPT = &Service{
	Name:           OpenAI.Name,
	Label:          OpenAI.Label,
	DefaultBaseURL: OpenAI.DefaultBaseURL,
	DefaultModel:   OpenAI.DefaultModel,
	APIKeyEnv:      OpenAI.APIKeyEnv,
	BaseURLEnv:     OpenAI.BaseURLEnv,
	Efforts:        OpenAI.Efforts,
	Images:         OpenAI.Images,
	silence:        wire.DefaultSilenceTimeout,
	searchTool:     webSearchName,
	signIn:         planSignIn,
	origin:         "openai-chatgpt",
	namespace:      "zest",
	noOutputLimit:  true,
	readModels:     planModels,
	offered:        planOffered,
	names:          namesChatModel,
	explain:        planRefusal,
	searchRefusal:  planSearchRefusal,
}

type planModel struct {
	Slug       string `json:"slug"`
	Name       string `json:"display_name"`
	Visibility string `json:"visibility"`
}

func planList(list []byte) ([]planModel, error) {
	var answer struct {
		Models []planModel `json:"models"`
	}
	if err := json.Unmarshal(list, &answer); err != nil {
		return nil, err
	}
	if answer.Models == nil {
		return nil, errors.New("it isn't a JSON object with a models list")
	}
	return slices.DeleteFunc(answer.Models, func(m planModel) bool { return domain.ModelProblem(m.Slug) != "" }), nil
}

func planModels(list []byte) ([]Model, error) {
	listed, err := planList(list)
	if err != nil {
		return nil, err
	}
	models := make([]Model, 0, len(listed))
	for _, m := range listed {
		models = append(models, Model{ID: m.Slug, window: openAIWindowOf(m.Slug), efforts: allEfforts, tools: domain.ToolsListed, vision: true, pricing: pricing{unsaid: true}})
	}
	return models, nil
}

func planOffered(ctx context.Context, a *Adapter) ([]domain.ModelChoice, error) {
	list, err := a.modelList(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := planList(list.body)
	if err != nil {
		return nil, list.unreadable(err)
	}
	if err := a.keepModels(list); err != nil {
		return nil, err
	}
	var choices []domain.ModelChoice
	for _, m := range listed {
		if m.Visibility != planListed {
			continue
		}
		choice := domain.ModelChoice{ID: m.Slug, Name: m.Name}
		if choice.Name == "" {
			choice.Name = m.Slug
		}
		if at := slices.IndexFunc(OpenAI.Models, func(c domain.ModelChoice) bool { return c.ID == m.Slug }); at >= 0 {
			choice.Strength = OpenAI.Models[at].Strength
		}
		choices = append(choices, choice)
	}
	if len(choices) == 0 {
		return nil, errors.New("your ChatGPT plan offers no model to Zest")
	}
	return choices, nil
}

var planWords = []string{planSignIn, planUsedUp, planNoScope}

func planRefusal(e apiError) (domain.ErrorKind, string, bool) {
	code := string(e.Code)
	switch strings.TrimPrefix(code, planCode) {
	case "usage_limit_exceeded":
		return domain.ErrorSpendLimit, planUsedUp, true
	case "user_not_eligible":
		return domain.ErrorPermission, "this ChatGPT account can't use its plan in other apps; use another account or an API key", true
	case "usage_unavailable", "user_unavailable":
		return domain.ErrorServer, "ChatGPT can't check your plan right now", true
	case "invalid_user":
		return domain.ErrorAuthentication, planSignIn, true
	case "route_not_supported":
		return domain.ErrorPermission, "OpenAI doesn't serve this request with a ChatGPT plan; an API key can use it", true
	case "unsupported_capability":
		what := "something Zest sent"
		if param, named := e.Param.(string); named {
			what = strconv.Quote(param)
		}
		return domain.ErrorInvalidRequest, "a ChatGPT plan doesn't allow " + what + " in a request", true
	}
	switch code {
	case "chatpass_v2_scope_not_authorized", "chatpass_v2_invalid_authorization_context":
		return domain.ErrorPermission, planNoScope, true
	}
	return 0, "", false
}

func planSearchRefusal(message string) string {
	if strings.Contains(message, `"`+planTool) || strings.Contains(message, webSearchName) {
		return planNoSearch
	}
	return ""
}
