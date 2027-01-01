package main

import (
	"errors"
	"fmt"
	"slices"

	"github.com/bezmoradi/zest/configs"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	longestAnswerKey = "model.max_output_tokens"
	stillWrong       = "something else in the config file is still wrong, and Zest doesn't start until you correct it: "
)

type modelCheck struct {
	keys    []string
	problem func(cfg configs.Config) (what, detail string)
	first   string
}

func modelChecks(provider string) []modelCheck {
	effortKey := "provider." + provider + ".effort"
	return []modelCheck{
		{keys: []string{exploreModelKey}, problem: exploreModelProblem, first: "unset " + exploreModelKey},
		{keys: []string{builderModelKey}, problem: builderModelProblem, first: "unset " + builderModelKey},
		{keys: []string{longestAnswerKey}, problem: longestAnswerProblem, first: "lower " + longestAnswerKey},
		{keys: []string{modelKey, exploreModelKey, builderModelKey, effortKey}, problem: effortProblem, first: "change " + effortKey},
	}
}

func checkModelSettings(cfg configs.Config) error {
	for _, check := range modelChecks(cfg.Provider) {
		if what, detail := check.problem(cfg); what != "" {
			return errors.New(what + detail)
		}
	}
	return nil
}

func savedWarnings(src configs.Sources, key string) (wrong, foreign error) {
	cfg, err := configs.Load(src)
	judged := err == nil
	if judged {
		err = checkModelSettings(cfg)
	}
	if err != nil {
		wrong = fmt.Errorf(stillWrong+"%w", err)
	}
	if key != modelKey && key != configs.ProviderNameKey {
		return wrong, nil
	}
	if !judged {
		if cfg, err = configs.LoadProviderAndModel(src); err != nil {
			return wrong, nil
		}
	}
	return wrong, foreignModel(cfg)
}

func foreignModel(cfg configs.Config) error {
	owner := builtInOwner(cfg, cfg.User.Model)
	if owner == "" {
		return nil
	}
	wiring := wiringOf(cfg)
	advice := conversation.OwnErrorf("run `zest config unset %s%s` to use %s's default model", configFlag(cfg), modelKey, wiring.label)
	return fmt.Errorf("%s is %s, a model of %s, but the provider is %s; %w", modelKey, configs.Quote(cfg.User.Model), owner, wiring.label, advice)
}

func startableAfter(changed string, wasLoadable bool, cfg configs.Config) error {
	for _, check := range modelChecks(cfg.Provider) {
		what, detail := check.problem(cfg)
		switch {
		case what == "":
		case slices.Contains(check.keys, changed):
			return errors.New(what + detail)
		case changed == configs.ProviderNameKey && wasLoadable:
			return fmt.Errorf("%s, so %s first", what, check.first)
		}
	}
	return nil
}

func exploreModelProblem(cfg configs.Config) (what, detail string) {
	return helperModelProblem(cfg, exploreModelKey, cfg.ExploreModel)
}

func builderModelProblem(cfg configs.Config) (what, detail string) {
	return helperModelProblem(cfg, builderModelKey, cfg.BuilderModel)
}

func helperModelProblem(cfg configs.Config, key, model string) (what, detail string) {
	if model == "" {
		return "", ""
	}
	if owner := builtInOwner(cfg, model); owner != "" {
		return fmt.Sprintf("%s %q isn't a model of the %s provider", key, model, cfg.Provider), "; it is a model of " + owner
	}
	wiring := wiringOf(cfg)
	if wiring.unusable == nil {
		return "", ""
	}
	if problem := wiring.unusable(model); problem != "" {
		return fmt.Sprintf("%s %q isn't a model Zest can use", key, model), ": " + problem
	}
	return "", ""
}

func builtInOwner(cfg configs.Config, model string) string {
	wiring := wiringOf(cfg)
	if wiring.server || wiring.takes(model) {
		return ""
	}
	for name, other := range providerWirings {
		if name != cfg.Provider && other.takes(model) {
			return other.label
		}
	}
	return ""
}

func longestAnswerProblem(cfg configs.Config) (what, detail string) {
	wiring := wiringOf(cfg)
	if wiring.longest == 0 || cfg.MaxOutputTokens <= wiring.longest {
		return "", ""
	}
	return fmt.Sprintf("%s is %d, but %s writes at most %d tokens in one answer", longestAnswerKey, cfg.MaxOutputTokens, wiring.label, wiring.longest), ""
}

func effortProblem(cfg configs.Config) (what, detail string) {
	levels := wiringOf(cfg).efforts
	if problem := conversation.EffortProblem(cfg.Model, cfg.Effort, levels(cfg.Model)); problem != "" {
		return problem, ""
	}
	for _, helper := range helperModels(cfg) {
		if problem := conversation.EffortProblem(helper.model, cfg.Effort, levels(helper.model)); problem != "" {
			return helper.key + " " + problem, ""
		}
	}
	return "", ""
}

type helperModel struct {
	key   string
	model string
}

func helperModels(cfg configs.Config) []helperModel {
	helpers := []helperModel{{exploreModelKey, cfg.ExploreModel}, {builderModelKey, cfg.BuilderModel}}
	return slices.DeleteFunc(helpers, func(h helperModel) bool { return h.model == "" })
}
