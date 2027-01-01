package acp

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	configModel    = "model"
	configEffort   = "effort"
	configMode     = "mode"
	effortNone     = "default"
	modeAsk        = "ask"
	modeAuto       = "autopilot"
	configReadOnly = "read_only"
)

func effortValue(choice string) string {
	if choice == effortNone {
		return ""
	}
	return choice
}

func (s *sess) chosen() (model, effort string) {
	model, effort = s.model, s.effort
	if s.setModel != "" {
		model = s.setModel
	}
	if s.setEffort != "" {
		effort = effortValue(s.setEffort)
	}
	return model, effort
}

func (s *sess) effortRefused(model, effort string) error {
	if problem := conversation.EffortProblem(s.a.cfg.Sanitizer.Reveal(model), effort, s.a.cfg.EffortLevels(model)); problem != "" {
		return invalidParams("Invalid params: %s", problem)
	}
	return nil
}

func (s *sess) configOptions() []configOption {
	s.mu.Lock()
	model, effort := s.chosen()
	s.mu.Unlock()
	mode := modeAsk
	if s.host.Autopilot.Autopilot() {
		mode = modeAuto
	}
	return []configOption{s.modelOption(model), s.effortOption(model, effort), modeOption(mode, s.a.cfg.NoLimits()), readOnlyOption(s.host.Info.ReadOnly)}
}

func (s *sess) modelOption(current string) configOption {
	reveal := s.a.cfg.Sanitizer.Reveal
	o := configOption{ConfigID: configModel, Name: "Model", Category: "model", Type: "select", CurrentValue: reveal(current), Description: "The model the next request goes to."}
	known := false
	for _, m := range s.a.cfg.Models {
		o.Options = append(o.Options, configChoice{Value: m.ID, Name: m.Name, Description: m.Description})
		known = known || m.ID == current
	}
	if !known {
		o.Options = append(o.Options, configChoice{Value: reveal(current), Name: reveal(current), Description: "The model this session uses, which isn't in Zest's model list."})
	}
	return o
}

func (s *sess) effortOption(model, current string) configOption {
	value := current
	if value == "" {
		value = effortNone
	}
	o := configOption{ConfigID: configEffort, Name: "Effort", Category: "thought_level", Type: "select", CurrentValue: s.a.cfg.Sanitizer.Reveal(value), Description: "The effort level every request asks for; the API rejects a level the model doesn't support."}
	for _, c := range append([]string{effortNone}, s.a.cfg.EffortLevels(model)...) {
		choice := configChoice{Value: s.a.cfg.Sanitizer.Reveal(c), Name: s.a.cfg.Sanitizer.Reveal(c)}
		if c == effortNone {
			choice.Name, choice.Description = "Model default", "The model's own default effort."
		}
		o.Options = append(o.Options, choice)
	}
	return o
}

func modeOption(current string, noLimits bool) configOption {
	limits := "except what autopilot still asks for"
	if noLimits {
		limits = "with no limits"
	}
	return configOption{
		ConfigID:     configMode,
		Name:         "Autopilot",
		Category:     "mode",
		Type:         "select",
		CurrentValue: current,
		Description:  "Whether commands and edits ask first.",
		Options: []configChoice{
			{Value: modeAsk, Name: "Ask", Description: "Every command and edit asks for permission."},
			{Value: modeAuto, Name: "Autopilot", Description: "Commands and edits run without asking, " + limits + "; only their file changes in the project can be undone, with `/undo` in a terminal session, so commit first."},
		},
	}
}

func readOnlyOption(on bool) configOption {
	current, about := "off", "Zest offers the model every tool: it can run commands and edit files, as your approval rules and autopilot allow."
	if on {
		current, about = "on", "Zest lets the model run no command and change none of your files: no command, edit, command tool, MCP tool or hook runs."
	}
	return configOption{
		ConfigID:     configReadOnly,
		Name:         "Read-only",
		Category:     "_read_only",
		Type:         "select",
		CurrentValue: current,
		Description:  "Set when the session opens: by `--read-only`, by agent.read_only in the config file, or because the session was read-only before; the editor can't switch it.",
		Options:      []configChoice{{Value: current, Name: current, Description: about}},
	}
}

func (a *Agent) setConfigOption(ctx context.Context, params jsontext.Value) (any, error) {
	var p setConfigParams
	if err := json.Unmarshal(params, &p); err != nil || p.SessionID == nil || p.ConfigID == nil || p.Type == nil || p.Value == nil {
		return nil, invalidParams("Invalid params: session/set_config_option needs sessionId, configId, type and value")
	}
	s := a.active(*p.SessionID)
	if s == nil {
		return nil, sessionNotFound(*p.SessionID)
	}
	if *p.Type != "id" {
		return nil, invalidParams("Invalid params: %q takes a value of type id, not %s", *p.ConfigID, *p.Type)
	}
	var value string
	if err := json.Unmarshal(p.Value, &value); err != nil {
		return nil, invalidParams("Invalid params: the value of %q must be a string", *p.ConfigID)
	}
	if err := s.setConfig(ctx, *p.ConfigID, value); err != nil {
		return nil, err
	}
	options := s.configOptions()
	s.send(configUpdate{SessionUpdate: "config_option_update", ConfigOptions: options})
	return configResult{ConfigOptions: options}, nil
}

func (s *sess) setConfig(ctx context.Context, id, value string) error {
	current := s.configOptions()
	idx := slices.IndexFunc(current, func(o configOption) bool { return o.ConfigID == id })
	if idx < 0 {
		return invalidParams("Invalid params: there is no config option %q; the options are model, effort, mode and read_only", id)
	}
	if id == configEffort {
		s.mu.Lock()
		model, _ := s.chosen()
		s.mu.Unlock()
		if err := s.effortRefused(model, effortValue(value)); err != nil {
			return err
		}
	}
	if !slices.ContainsFunc(current[idx].Options, func(c configChoice) bool { return c.Value == value }) {
		return invalidParams("Invalid params: %q isn't one of the values of %q", value, id)
	}
	switch id {
	case configReadOnly:
		return nil
	case configModel:
		return s.switchModel(ctx, value)
	case configEffort:
		return s.switchEffort(value)
	}
	err := s.host.Autopilot.SetAutopilot(ctx, value == modeAuto)
	switch {
	case errors.Is(err, permission.ErrAutopilotAtHome):
		return invalidParams("Invalid params: %s", err.Error())
	case err != nil:
		return newError(codeInternal, "Internal error: switching autopilot: %s", err.Error())
	}
	return nil
}

func (s *sess) switchModel(ctx context.Context, model string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, effort := s.chosen()
	if err := s.effortRefused(model, effort); err != nil {
		return err
	}
	if s.current != nil {
		s.setModel = model
		return nil
	}
	s.setModel = ""
	if err := s.applyModel(ctx, model); err != nil {
		return newError(codeInternal, "Internal error: switching the model: %s", err.Error())
	}
	return nil
}

func (s *sess) switchEffort(choice string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != nil {
		s.setEffort = choice
		return nil
	}
	s.setEffort = ""
	if err := s.applyEffort(choice); err != nil {
		return newError(codeInternal, "Internal error: changing the effort: %s", err.Error())
	}
	return nil
}

func (s *sess) applyEffort(choice string) error {
	level := effortValue(choice)
	if err := s.host.Effort.SetEffort(level); err != nil {
		return err
	}
	s.effort = level
	return nil
}

func (s *sess) applyModel(ctx context.Context, model string) error {
	if err := s.host.Model.SetModel(ctx, model); err != nil {
		return err
	}
	s.model = model
	return nil
}
