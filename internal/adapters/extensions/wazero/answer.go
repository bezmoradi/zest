package wazero

import (
	"context"
	"slices"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type lookAnswer struct {
	Elements *[]lookElement `json:"elements"`
}

type lookElement struct {
	Kind string    `json:"kind"`
	Rows []lookRow `json:"rows"`
}

type lookRow struct {
	Indent  int         `json:"indent,omitzero"`
	EachRow bool        `json:"each_row,omitzero"`
	Pieces  []lookPiece `json:"pieces"`
	Between lookPiece   `json:"between,omitzero"`
}

type lookPiece struct {
	Mark   string `json:"mark,omitzero"`
	ASCII  string `json:"ascii,omitzero"`
	Slot   string `json:"slot,omitzero"`
	Role   string `json:"role,omitzero"`
	Bold   bool   `json:"bold,omitzero"`
	Italic bool   `json:"italic,omitzero"`
	Faint  bool   `json:"faint,omitzero"`
}

func (s *Session) Look(ctx context.Context, scope domain.DoorScope, doors ports.DoorKeeper, e domain.ActiveExtension, light bool) (screen.AnswerLook, error) {
	payload := map[string]any{"root": scope.Root, "light": light}
	raw, err := s.run(ctx, scope, doors, e, domain.KindAnswer, payload, domain.MaxDrawnOutputBytes)
	if err != nil {
		return screen.AnswerLook{}, err
	}
	var answer lookAnswer
	if err := strict(raw, &answer); err != nil {
		return screen.AnswerLook{}, badOutput("%s", wireProblem(err))
	}
	if answer.Elements == nil {
		return screen.AnswerLook{}, badOutput("answer needs elements")
	}
	var look screen.AnswerLook
	for _, given := range *answer.Elements {
		element := screen.Element{Kind: screen.Kind(given.Kind)}
		for _, row := range given.Rows {
			drawn := screen.Row{Indent: row.Indent, EachRow: row.EachRow}
			for _, piece := range row.Pieces {
				drawn.Pieces = append(drawn.Pieces, pieceOf(&look, piece))
			}
			if row.Between != (lookPiece{}) {
				drawn.Between = pieceOf(&look, row.Between)
			}
			element.Pattern.Rows = append(element.Pattern.Rows, drawn)
		}
		look.Elements = append(look.Elements, element)
	}
	return look, nil
}

func pieceOf(look *screen.AnswerLook, given lookPiece) screen.Piece {
	piece := screen.Piece{Slot: screen.Slot(given.Slot), Role: roleOr(given.Role, screen.Plain), Bold: given.Bold, Italic: given.Italic, Faint: given.Faint}
	if given.Mark == "" && given.ASCII == "" {
		return piece
	}
	piece.Mark = given.Mark
	mark := screen.Mark{Name: piece.Mark, Text: given.Mark, ASCII: given.ASCII}
	if !slices.Contains(look.Marks, mark) {
		look.Marks = append(look.Marks, mark)
	}
	return piece
}
