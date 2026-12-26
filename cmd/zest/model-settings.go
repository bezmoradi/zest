package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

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

func savedWarnings(src configs.Sources, key string) (wrong, foreign string) {
	cfg, err := configs.Load(src)
	judged := err == nil
	if judged {
		err = checkModelSettings(cfg)
	}
	if err != nil {
		wrong = stillWrong + err.Error()
	}
	if key != modelKey && key != configs.ProviderNameKey {
		return wrong, ""
	}
	if !judged {
		if cfg, err = configs.LoadProviderAndModel(src); err != nil {
			return wrong, ""
		}
	}
	return wrong, foreignModel(cfg)
}

func foreignModel(cfg configs.Config) string {
	owner := builtInOwner(cfg, cfg.User.Model)
	if owner == "" {
		return ""
	}
	wiring := wiringOf(cfg)
	advice := fmt.Sprintf("run %s %s to use %s's default model", configCommand(cfg, "unset"), modelKey, wiring.label)
	if wiring.onlyInstalled() {
		advice = fmt.Sprintf("run %s %s <model> with a model that `%s list` shows", configCommand(cfg, "set"), modelKey, cfg.Provider)
	}
	return fmt.Sprintf("%s is %s, a model of %s, but the provider is %s; %s", modelKey, configs.Quote(cfg.User.Model), owner, wiring.label, advice)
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
	if cfg.ExploreModel == "" {
		return "", ""
	}
	isNot := fmt.Sprintf("%s %q isn't a model of the %s provider", exploreModelKey, cfg.ExploreModel, cfg.Provider)
	if wiringOf(cfg).anyListed {
		if owner := builtInOwner(cfg, cfg.ExploreModel); owner != "" {
			return isNot, "; it is a model of " + owner
		}
		return "", ""
	}
	var ids []string
	for _, c := range wiringOf(cfg).models() {
		if c.ID == cfg.ExploreModel {
			return "", ""
		}
		ids = append(ids, c.ID)
	}
	return isNot, "; its models are " + strings.Join(ids, ", ")
}

func builtInOwner(cfg configs.Config, model string) string {
	wiring := wiringOf(cfg)
	if wiring.has(model) {
		return ""
	}
	var owners []string
	for _, name := range slices.Sorted(maps.Keys(providerWirings)) {
		if w := providerWirings[name]; name != cfg.Provider && (!w.anyListed || !wiring.anyListed) && w.has(model) {
			owners = append(owners, w.label)
		}
	}
	return conversation.JoinAnd(owners)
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
	if cfg.ExploreModel == "" {
		return "", ""
	}
	if problem := conversation.EffortProblem(cfg.ExploreModel, cfg.Effort, levels(cfg.ExploreModel)); problem != "" {
		return exploreModelKey + " " + problem, ""
	}
	return "", ""
}
