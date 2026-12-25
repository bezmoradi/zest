package main

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/configs"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const longestAnswerKey = "model.max_output_tokens"

type modelCheck struct {
	keys    []string
	problem func(cfg configs.Config) (what, detail string)
	first   string
}

func modelChecks(provider string) []modelCheck {
	effortKey := "provider." + provider + ".effort"
	return []modelCheck{
		{keys: []string{exploreModelKey}, problem: exploreModelProblem, first: "unset " + exploreModelKey},
		{keys: []string{longestAnswerKey}, problem: longestAnswerProblem, first: "lower " + longestAnswerKey},
		{keys: []string{modelKey, exploreModelKey, effortKey}, problem: effortProblem, first: "change " + effortKey},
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

func startableAfter(changed string, wasLoadable bool, cfg configs.Config) (stillWrong, refused error) {
	for _, check := range modelChecks(cfg.Provider) {
		what, detail := check.problem(cfg)
		switch {
		case what == "":
		case slices.Contains(check.keys, changed):
			return nil, errors.New(what + detail)
		case changed != providerKey || !wasLoadable:
			stillWrong = cmp.Or(stillWrong, errors.New(what+detail))
		default:
			return nil, fmt.Errorf("%s, so %s first", what, check.first)
		}
	}
	return stillWrong, nil
}

func exploreModelProblem(cfg configs.Config) (what, detail string) {
	if cfg.ExploreModel == "" || providerWirings[cfg.Provider].anyListed {
		return "", ""
	}
	var ids []string
	for _, c := range providerWirings[cfg.Provider].models() {
		if c.id == cfg.ExploreModel {
			return "", ""
		}
		ids = append(ids, c.id)
	}
	return fmt.Sprintf("%s %q isn't a model of the %s provider", exploreModelKey, cfg.ExploreModel, cfg.Provider), "; its models are " + strings.Join(ids, ", ")
}

func longestAnswerProblem(cfg configs.Config) (what, detail string) {
	wiring := providerWirings[cfg.Provider]
	if wiring.longest == 0 || cfg.MaxOutputTokens <= wiring.longest {
		return "", ""
	}
	return fmt.Sprintf("%s is %d, but %s writes at most %d tokens in one answer", longestAnswerKey, cfg.MaxOutputTokens, wiring.label, wiring.longest), ""
}

func effortProblem(cfg configs.Config) (what, detail string) {
	levels := providerWirings[cfg.Provider].efforts
	if problem := conversation.EffortProblem(cfg.Model, cfg.Effort, levels(cfg.Model)); problem != "" {
		return problem, ""
	}
	if cfg.ExploreModel == "" {
		return "", ""
	}
	if problem := conversation.EffortProblem(cfg.ExploreModel, cfg.Effort, levels(cfg.ExploreModel)); problem != "" {
		return exploreModelKey + " " + problem, ""
	}
	return "", ""
}
