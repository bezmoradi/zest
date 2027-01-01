package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/permission/services"
	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
	screenports "github.com/bezmoradi/zest/internal/core/screen/ports"
	screenservices "github.com/bezmoradi/zest/internal/core/screen/services"
)

func (s *uiSessions) hideKeys(text string) string {
	hide := func(text string) string { return agentdomain.HideKeys(text, s.secrets()) }
	return agentdomain.HideAsShown(text, hide, s.sanitizer.Sanitize)
}

func (s *uiSessions) useItems(root string) {
	s.mu.Lock()
	cfg, active, keeps := s.cfg, s.extensions.active, s.ownOnly
	s.mu.Unlock()
	var sources []screenservices.Source
	for _, item := range cfg.User.Items {
		sources = append(sources, screenservices.Source{
			Name: item.Name, Script: true, Items: []string{item.Name}, Off: !screen.OtherScript.Runs(s.isolate),
			Same: fmt.Sprintf("%#v in %s", item, root),
			Asks: scriptItem{sessions: s, name: item.Name, command: item.Command},
		})
	}
	for _, e := range active {
		if len(e.Items) == 0 || e.Unavailable != "" {
			continue
		}
		names := make([]string, 0, len(e.Items))
		for _, item := range e.Items {
			names = append(names, screen.PanelItemName(e.Name, item))
		}
		sources = append(sources, screenservices.Source{
			Name: e.Name, Items: names,
			Same: fmt.Sprintf("%#v in %s", e, root),
			Asks: panelItem{sessions: s, extension: e},
		})
	}
	for _, entry := range cfg.User.Extensions {
		runs := slices.ContainsFunc(sources, func(given screenservices.Source) bool { return !given.Script && given.Name == entry.Name })
		if entry.Use.Panel && !runs {
			sources = append(sources, screenservices.Source{Name: entry.Name, Items: []string{screen.PanelItemName(entry.Name, "")}, Off: true})
		}
	}
	s.items.Use(s.ctx, sources, keeps)
	s.drawers.Use(s.ctx, s.drawersOf(active, root), keeps)
}

func (s *uiSessions) drawersOf(active []agentdomain.ActiveExtension, root string) []screenservices.Drawer {
	var drawers []screenservices.Drawer
	for _, e := range active {
		drawer := screenservices.Drawer{Name: e.Name, Same: fmt.Sprintf("%#v in %s", e, root)}
		if len(e.Commands) > 0 {
			commands := drawer
			commands.Commands, commands.Screens = s.commandsOf(e), commandScreens{sessions: s, extension: e}
			drawers = append(drawers, commands)
		}
		if e.Unavailable != "" {
			continue
		}
		if e.Sign != "" && screen.OtherCompletions.Runs(s.isolate) {
			words := drawer
			words.Sign, words.Words = e.Sign, suggester{sessions: s, extension: e}
			drawers = append(drawers, words)
		}
		if len(e.ViewTools) > 0 {
			view := drawer
			view.Tools, view.MostBytes, view.Results = e.ViewTools, e.MaxInputBytes, resultView{sessions: s, extension: e}
			drawers = append(drawers, view)
		}
		if e.Answers {
			drawer.Answers = answerLook{sessions: s, extension: e}
			drawers = append(drawers, drawer)
		}
	}
	return drawers
}

type scriptItem struct {
	sessions *uiSessions
	name     string
	command  []string
}

var _ screenports.ItemSource = scriptItem{}

func (i scriptItem) Ask(ctx context.Context, q screen.Question) (screen.Reply, error) {
	sh, cfg, err := i.sessions.shellFor(ctx, q.Root)
	if err != nil {
		return screen.Reply{}, err
	}
	env, err := execution.HardenGit(commandEnv(cfg))
	if err != nil {
		return screen.Reply{}, err
	}
	res, err := sh.runner.Run(ctx, execution.RunOptions{CallID: "item-" + i.name, Args: i.command, Dir: q.Root, Env: env, MaxOutputBytes: screen.MaxScriptOutputBytes}, nil)
	switch {
	case errors.Is(err, execution.ErrProgramNotFound):
		return screen.Reply{}, errors.New(execution.MissingProgram(err, i.command[0]))
	case err != nil:
		return screen.Reply{}, err
	}
	return screen.ScriptReply(i.name, screen.ScriptRun{
		Cancelled: res.Cancelled, Signal: res.Signal, ExitCode: res.ExitCode,
		Printed: i.sessions.hideKeys(string(res.Stdout.Head)),
		Said:    agentdomain.ExtensionShown(i.sessions.hideKeys(string(res.Stderr.Head))),
	})
}

type panelItem struct {
	sessions  *uiSessions
	extension agentdomain.ActiveExtension
}

var _ screenports.ItemSource = panelItem{}

func (i panelItem) Ask(ctx context.Context, q screen.Question) (screen.Reply, error) {
	s := i.sessions
	q.Status.Folder, q.Status.Model = s.hideKeys(q.Status.Folder), s.hideKeys(q.Status.Model)
	doors := s.drawingDoors(q.Root)
	scope := agentservices.DrawingScope(agentdomain.DoorScope{SessionID: q.Session, Root: q.Root, Kind: agentdomain.KindPanel}, q.ReadOnly)
	texts, err := processExtensions().Panel(ctx, scope, doors, i.extension, q.Status)
	return screen.Reply{Texts: texts, NetworkUses: doors.NetworkUses()}, err
}

func (s *uiSessions) drawingDoors(root string) *agentservices.DrawingDoors {
	never := services.NewPolicy(services.PolicyConfig{RootHoldsHome: rootHoldsHome(root), NeverAsks: agentservices.NeverAsks, Places: places(s.config().Paths)}, nil)
	return agentservices.NewDrawingDoors(denyFirst(s.allowlist, never))
}

type resultView struct {
	sessions  *uiSessions
	extension agentdomain.ActiveExtension
}

var _ screenports.ResultDrawer = resultView{}

func (r resultView) View(ctx context.Context, v screen.Viewed) (screen.ViewReply, error) {
	doors := r.sessions.drawingDoors(v.Root)
	scope := agentservices.DrawingScope(agentdomain.DoorScope{SessionID: v.Session, CallID: v.CallID, Root: v.Root, Kind: agentdomain.KindView, Tool: v.Tool}, v.ReadOnly)
	records, err := processExtensions().View(ctx, scope, doors, r.extension, v)
	return screen.ViewReply{Records: records, NetworkUses: doors.NetworkUses()}, err
}

type answerLook struct {
	sessions  *uiSessions
	extension agentdomain.ActiveExtension
}

var _ screenports.AnswerDrawer = answerLook{}

func (a answerLook) Look(ctx context.Context, q screen.LookQuestion) (screen.LookReply, error) {
	doors := a.sessions.drawingDoors(q.Root)
	scope := agentservices.DrawingScope(agentdomain.DoorScope{SessionID: q.Session, Root: q.Root, Kind: agentdomain.KindAnswer}, q.ReadOnly)
	look, err := processExtensions().Look(ctx, scope, doors, a.extension, q.Light)
	return screen.LookReply{Look: look, NetworkUses: doors.NetworkUses()}, err
}

func (s *uiSessions) commandsOf(e agentdomain.ActiveExtension) []screen.OtherCommand {
	off := ""
	switch {
	case !screen.OtherCommands.Runs(s.isolate):
		off = "extensions bring no commands under `--isolate`"
	case e.Unavailable != "":
		off = "the extension is unavailable for this session: it " + e.Unavailable
	}
	commands := make([]screen.OtherCommand, 0, len(e.Commands))
	for _, c := range e.Commands {
		commands = append(commands, screen.OtherCommand{Extension: e.Name, Name: c.Name, About: s.hideKeys(cmp.Or(c.About, "unavailable for this session")), Off: off})
	}
	return commands
}

type commandScreens struct {
	sessions  *uiSessions
	extension agentdomain.ActiveExtension
}

var _ screenports.CommandScreens = commandScreens{}

func (c commandScreens) Open(ctx context.Context, q screen.CommandQuestion) (screen.CommandReply, error) {
	doors := c.sessions.drawingDoors(q.Root)
	scope := agentservices.DrawingScope(agentdomain.DoorScope{SessionID: q.Session, Root: q.Root, Kind: agentdomain.KindCommand, Tool: q.Command}, q.ReadOnly)
	reply, err := processExtensions().Command(ctx, scope, doors, c.extension, q.Chosen)
	reply.NetworkUses, reply.Input = doors.NetworkUses(), c.sessions.sanitizer.Prose(reply.Input)
	return reply, err
}

type suggester struct {
	sessions  *uiSessions
	extension agentdomain.ActiveExtension
}

var _ screenports.Suggester = suggester{}

func (w suggester) Suggest(ctx context.Context, q screen.SuggestQuestion) (screen.SuggestReply, error) {
	doors := w.sessions.drawingDoors(q.Root)
	scope := agentservices.DrawingScope(agentdomain.DoorScope{SessionID: q.Session, Root: q.Root, Kind: agentdomain.KindCompletion}, q.ReadOnly)
	given, err := processExtensions().Completion(ctx, scope, doors, w.extension, q.Word)
	return screen.SuggestReply{Suggestions: given, NetworkUses: doors.NetworkUses()}, err
}
