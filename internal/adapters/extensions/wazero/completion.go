package wazero

import (
	"context"
	"errors"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type completionKindWire struct {
	Sign *string `json:"sign"`
}

type completionAnswer struct {
	Suggestions *[]suggestionWire `json:"suggestions"`
}

type suggestionWire struct {
	Text  string `json:"text"`
	About string `json:"about,omitzero"`
}

func validateCompletion(raw []byte) (string, error) {
	var kind completionKindWire
	if err := strict(raw, &kind); err != nil || kind.Sign == nil {
		return "", errors.New("describe's kinds.completion must be {\"sign\": \"#\"}, the sign before the words it completes")
	}
	return *kind.Sign, screen.CheckOtherSign(*kind.Sign)
}

func (s *Session) Completion(ctx context.Context, scope domain.DoorScope, doors ports.DoorKeeper, e domain.ActiveExtension, word string) ([]screen.Suggestion, error) {
	payload := map[string]any{"root": scope.Root, "word": word}
	raw, err := s.run(ctx, scope, doors, e, domain.KindCompletion, payload, domain.MaxDrawnOutputBytes)
	if err != nil {
		return nil, err
	}
	var answer completionAnswer
	if err := strict(raw, &answer); err != nil {
		return nil, badOutput("%s", wireProblem(err))
	}
	if answer.Suggestions == nil {
		return nil, badOutput("completion needs suggestions, [] for none")
	}
	given := make([]screen.Suggestion, 0, len(*answer.Suggestions))
	for _, s := range *answer.Suggestions {
		given = append(given, screen.Suggestion{Text: s.Text, About: s.About})
	}
	return given, nil
}
