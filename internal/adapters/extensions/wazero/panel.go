package wazero

import (
	"context"
	"errors"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type panelKindWire struct {
	Items *[]string `json:"items"`
}

type panelAnswer struct {
	Items *map[string]panelItem `json:"items"`
}

type panelItem struct {
	Forms *[]panelForm `json:"forms"`
}

type panelForm struct {
	Name   string `json:"name,omitzero"`
	Text   string `json:"text"`
	Role   string `json:"role,omitzero"`
	MayCut bool   `json:"may_cut,omitzero"`
}

func validatePanel(raw []byte) ([]string, error) {
	var kind panelKindWire
	if err := strict(raw, &kind); err != nil || kind.Items == nil {
		return nil, errors.New("describe's kinds.panel must be {\"items\": [...]}, the names of its items")
	}
	return *kind.Items, screen.CheckPanelItems(*kind.Items)
}

func statusWire(s screen.Status) map[string]any {
	return object(map[string]any{
		"folder":            s.Folder,
		"model":             s.Model,
		"effort":            s.Effort,
		"has_effort_levels": s.HasEffortLevels,
		"shells":            s.Shells,
		"draft_kept":        s.DraftKept,
		"context": object(map[string]any{
			"shown":       s.Context.Shown,
			"percent":     s.Context.Percent,
			"nearly_full": s.Context.NearlyFull,
		}),
		"cost": object(map[string]any{
			"unknown": s.Cost.Unknown,
			"plan":    s.Cost.Plan,
			"session": s.Cost.Session,
			"run":     s.Cost.Run,
			"limit":   s.Cost.Limit,
		}),
	})
}

func (s *Session) Panel(ctx context.Context, scope domain.DoorScope, doors ports.DoorKeeper, e domain.ActiveExtension, status screen.Status) ([]screen.NamedText, error) {
	payload := map[string]any{"root": scope.Root, "status": statusWire(status)}
	raw, err := s.run(ctx, scope, doors, e, domain.KindPanel, payload, domain.MaxDrawnOutputBytes)
	if err != nil {
		return nil, err
	}
	var answer panelAnswer
	if err := strict(raw, &answer); err != nil {
		return nil, badOutput("%s", wireProblem(err))
	}
	if answer.Items == nil {
		return nil, badOutput("panel needs items")
	}
	texts := make([]screen.NamedText, 0, len(*answer.Items))
	for name, item := range *answer.Items {
		if item.Forms == nil {
			return nil, badOutput("the item %q needs forms", domain.ExtensionShown(name))
		}
		named := screen.NamedText{Item: screen.PanelItemName(e.Name, name)}
		for _, form := range *item.Forms {
			named.Text.Forms = append(named.Text.Forms, screen.Form{Name: form.Name, Text: form.Text, Role: roleOr(form.Role, screen.Plain), MayCut: form.MayCut})
		}
		texts = append(texts, named)
	}
	return texts, nil
}

func roleOr(given string, without screen.Role) screen.Role {
	if given == "" {
		return without
	}
	return screen.Role(given)
}
