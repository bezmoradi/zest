package wazero

import (
	"context"
	"errors"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

type commandKindWire struct {
	Commands *[]commandWire `json:"commands"`
}

type commandWire struct {
	Name  string `json:"name"`
	About string `json:"about"`
}

type commandAnswer struct {
	List     *commandScreen `json:"list,omitzero"`
	Report   *commandScreen `json:"report,omitzero"`
	Question *commandScreen `json:"question,omitzero"`
	Input    *string        `json:"input,omitzero"`
}

type commandScreen struct {
	Title string       `json:"title,omitzero"`
	Rows  []viewRecord `json:"rows"`
}

func validateCommands(raw []byte) ([]domain.ExtensionCommand, error) {
	var kind commandKindWire
	if err := strict(raw, &kind); err != nil || kind.Commands == nil {
		return nil, errors.New("describe's kinds.command must be {\"commands\": [{\"name\": ..., \"about\": ...}]}")
	}
	commands := make([]domain.ExtensionCommand, 0, len(*kind.Commands))
	shown := make([]screen.OtherCommand, 0, len(*kind.Commands))
	for _, c := range *kind.Commands {
		commands = append(commands, domain.ExtensionCommand{Name: c.Name, About: c.About})
		shown = append(shown, screen.OtherCommand{Name: c.Name, About: c.About})
	}
	return commands, screen.CheckOtherCommands(shown)
}

func (s *Session) Command(ctx context.Context, scope domain.DoorScope, doors ports.DoorKeeper, e domain.ActiveExtension, chosen []string) (screen.CommandReply, error) {
	payload := map[string]any{"root": scope.Root, "name": scope.Tool, "chosen": append([]string{}, chosen...)}
	raw, err := s.run(ctx, scope, doors, e, domain.KindCommand, payload, domain.MaxDrawnOutputBytes)
	if err != nil {
		return screen.CommandReply{}, err
	}
	var answer commandAnswer
	if err := strict(raw, &answer); err != nil {
		return screen.CommandReply{}, badOutput("%s", wireProblem(err))
	}
	var reply screen.CommandReply
	given := 0
	for shape, shown := range map[screen.ScreenShape]*commandScreen{screen.ListScreen: answer.List, screen.ReportScreen: answer.Report, screen.QuestionScreen: answer.Question} {
		if shown != nil {
			given++
			reply.Screen = screen.OtherScreen{Shape: shape, Title: shown.Title, Rows: viewRecords(shown.Rows)}
		}
	}
	if answer.Input != nil {
		given++
		reply.Input = *answer.Input
	}
	if given != 1 {
		return screen.CommandReply{}, badOutput("command needs one of list, report, question and input, and has %d", given)
	}
	return reply, nil
}
