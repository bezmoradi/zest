package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/bezmoradi/zest/internal/core/contracts"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	switchAgentsMD            = "agents-md"
	switchEdit                = "edit"
	switchExplore             = "explore"
	switchLimitSummary        = "limit-summary"
	switchOutputLimitContinue = "output-limit-continue"
	switchRead                = "read"
	switchRepeatStop          = "repeat-stop"
	switchSearch              = "search"
	switchSkills              = "skills"
)

func modelMechanisms() []string {
	return []string{switchAgentsMD, switchEdit, switchExplore, switchLimitSummary, switchOutputLimitContinue, switchRead, switchRepeatStop, switchSearch, switchSkills}
}

type evalOff struct {
	names []string
}

func addEvalOffFlag(flags *pflag.FlagSet, off *evalOff) error {
	flags.Var(off, "eval-off", "")
	if err := flags.MarkHidden("eval-off"); err != nil {
		return fmt.Errorf("hiding --eval-off: %w", err)
	}
	return nil
}

func (e *evalOff) String() string { return strings.Join(e.names, ",") }

func (e *evalOff) Type() string { return "name" }

func (e *evalOff) Set(name string) error {
	if !slices.Contains(modelMechanisms(), name) {
		return fmt.Errorf("%q isn't a mechanism Zest can switch off; --eval-off takes only model mechanisms (%s)", name, strings.Join(modelMechanisms(), ", "))
	}
	if !slices.Contains(e.names, name) {
		e.names = append(e.names, name)
		slices.Sort(e.names)
	}
	return nil
}

func (e evalOff) keeps(mechanism string) bool {
	return !slices.Contains(e.names, mechanism)
}

func settleEvalOff(flag evalOff, resuming bool, h session.Header) (evalOff, error) {
	settled := flag
	if resuming {
		recorded := evalOff{}
		for _, name := range h.EvalOff {
			if err := recorded.Set(name); err != nil {
				return evalOff{}, fmt.Errorf("session %s was started with an eval switch this Zest doesn't have, so it can't keep it: %w", h.SessionID, err)
			}
		}
		if len(flag.names) > 0 && !slices.Equal(flag.names, recorded.names) {
			return evalOff{}, usageError{fmt.Sprintf("session %s was started %s, and a resumed session keeps its eval switches, so give the same --eval-off names or none",
				h.SessionID, startedWith(recorded))}
		}
		settled = recorded
	}
	return settled, nil
}

func startedWith(recorded evalOff) string {
	if len(recorded.names) == 0 {
		return "without --eval-off"
	}
	parts := make([]string, 0, len(recorded.names))
	for _, name := range recorded.names {
		parts = append(parts, "--eval-off "+name)
	}
	return "with " + strings.Join(parts, " ")
}

func evalSessionRefused(h session.Header, sanitizer contracts.Sanitizer) error {
	if len(h.EvalOff) == 0 {
		return nil
	}
	id := sanitizer.Reveal(h.SessionID)
	return usageError{fmt.Sprintf("session %s was started with --eval-off for an eval, which only zest --print keeps; resume it with zest --print --resume %s", id, id)}
}

func providerRefused(h session.Header, provider string, sanitizer contracts.Sanitizer) error {
	if h.Provider == provider {
		return nil
	}
	return usageError{fmt.Sprintf("session %s uses the provider %s, which this Zest isn't set up for", sanitizer.Reveal(h.SessionID), sanitizer.Reveal(h.Provider))}
}
