package wazero

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type viewAnswer struct {
	Records []viewRecord `json:"records,omitzero"`
}

type viewRecord struct {
	Name   string      `json:"name,omitzero"`
	Values []viewValue `json:"values,omitzero"`
	Text   []viewValue `json:"text,omitzero"`
}

type viewValue struct {
	Text   string `json:"text"`
	Role   string `json:"role,omitzero"`
	Number bool   `json:"number,omitzero"`
}

func (s *Session) View(ctx context.Context, scope domain.DoorScope, doors ports.DoorKeeper, e domain.ActiveExtension, v screen.Viewed) ([]screen.Record, error) {
	payload := map[string]any{"root": scope.Root, "tool": v.Tool, "call_id": v.CallID, "input": v.Input, "state": v.State, "text": v.Text}
	if v.HasExitCode {
		payload["exit_code"] = v.ExitCode
	}
	raw, err := s.run(ctx, scope, doors, e, domain.KindView, payload, domain.MaxDrawnOutputBytes)
	if err != nil {
		return nil, err
	}
	var answer viewAnswer
	if err := strict(raw, &answer); err != nil {
		return nil, badOutput("%s", wireProblem(err))
	}
	return viewRecords(answer.Records), nil
}

func viewRecords(given []viewRecord) []screen.Record {
	records := make([]screen.Record, 0, len(given))
	for _, r := range given {
		records = append(records, screen.Record{Name: r.Name, Values: viewValues(r.Values), Text: viewValues(r.Text)})
	}
	return records
}

func viewValues(given []viewValue) []screen.Value {
	values := make([]screen.Value, 0, len(given))
	for _, value := range given {
		values = append(values, screen.Value{Text: value.Text, Role: roleOr(value.Role, screen.Plain), Exact: true, Number: value.Number})
	}
	return values
}
