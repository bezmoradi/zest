package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

type SessionDeps struct {
	Sessions     sessionports.Sessions
	Workspaces   ports.Workspaces
	Instructions ports.ProjectInstructions
	Sink         ports.EventSink
	Outputs      sessionports.OutputStore
	Tracer       contracts.Tracer

	Changes            ports.ChangeFinder
	Commits            ports.CommitReader
	Reviews            sessionports.ReviewStore
	ReviewPrompts      domain.ReviewPrompts
	ReviewInstructions ports.ProjectInstructions
	FindingsTool       ports.FindingsTool
	Notes              ports.SessionNotes
	TypedText          func(message string) string
	Snapshots          sessionports.SnapshotStore
	Filters            ports.FilterRunner
	Checks             ports.CheckRunner
	Sanitizer          contracts.Sanitizer
}

type SessionConfig struct {
	ZestVersion           string
	ResendInterruptedOnce bool
	HiddenKeys            func() []string
	WaysOn                domain.WaysOn
	ResumeCommand         func(id string) string
}

type SessionSettings struct {
	Model            string
	ExploreModel     string
	Provider         string
	Client           conversationports.Provider
	MaxOutputTokens  int
	Limits           domain.Limits
	ChecksMustFinish bool
	Runner           string
	Snapshot         []session.Setting
	Autopilot        bool
	ReadOnly         bool
	Builder          bool
	Web              bool
	ExploreApprover  permissionports.Approver
	Asker            ports.Questioner
}

type Session struct {
	Header        session.Header
	Info          domain.SessionInfo
	Skills        domain.Skills
	SkillCommands ports.SkillCommands
	Agents        domain.Agents
	Hooks         []domain.Hook
	Journal       sessionports.Journal
	State         session.Resumed
	Recovery      session.RecoveryReport
	LeftReadOnly  bool
	LeftBuilder   bool
	LastActivity  time.Time
	Forked        bool
	workspace     ports.Workspace
}

func (s Session) Watch() ports.ShellWatch {
	return s.workspace.Watch
}

type Sessions struct {
	deps SessionDeps
	cfg  SessionConfig
}

func NewSessions(deps SessionDeps, cfg SessionConfig) *Sessions {
	return &Sessions{deps: deps, cfg: cfg}
}

func (s *Sessions) Create(ctx context.Context, root string, settings SessionSettings) (Session, error) {
	ws, err := s.deps.Workspaces.For(ctx, root)
	if err != nil {
		return Session{}, err
	}
	started := time.Now()
	id := NewSessionID(started)
	header := session.Header{
		SchemaVersion: session.SchemaVersion,
		SessionID:     id,
		Created:       started,
		Root:          root,
		Model:         settings.Model,
		Provider:      settings.Provider,
		ShellPath:     ws.ShellPath,
		ShellVersion:  ws.ShellVersion,
		ShellRunner:   settings.Runner,
		ZestVersion:   s.cfg.ZestVersion,
		System: domain.SystemPrompt(domain.PromptFacts{
			OS:           ws.OS,
			ShellPath:    ws.ShellPath,
			ShellVersion: ws.ShellVersion,
			SessionRoot:  root,
			StartedAt:    started,
		}),
		Tools: ws.Tools.Specs(),
		Web:   conversation.SwitchWeb(settings.Web),
	}
	journal, err := s.deps.Sessions.Create(header, settings.Snapshot)
	if err != nil {
		return Session{}, err
	}
	created := s.session(header, header.Model, ws, journal, session.Resumed{})
	created.LeftReadOnly = settings.ReadOnly
	return created, nil
}

func (s *Sessions) Resume(ctx context.Context, opened sessionports.Opened, chooser sessionports.RecoveryChooser) (Session, error) {
	h := opened.Loaded.Header
	report, err := s.deps.Sessions.Recover(ctx, opened, chooser)
	if err != nil {
		return Session{}, fmt.Errorf("recovering session %s: %w", h.SessionID, err)
	}
	if report.Blocked != nil {
		return Session{Header: h, Journal: opened.Journal, Recovery: report}, nil
	}
	ws, err := s.deps.Workspaces.For(ctx, h.Root)
	if err != nil {
		return Session{}, err
	}
	resumed := s.session(h, opened.Loaded.Model(), ws, opened.Journal, report.Resumed)
	resumed.Recovery = report
	if len(report.Resumed.History) > 0 {
		resumed.LastActivity, resumed.Forked = opened.Loaded.LastActivity(), opened.Loaded.JustForked()
	}
	resumed.LeftReadOnly = opened.Loaded.ReadOnly()
	resumed.LeftBuilder = opened.Loaded.Builder()
	return resumed, nil
}

func (s *Sessions) Runner(ctx context.Context, sess Session, settings SessionSettings, approver permissionports.Approver) (*Runner, error) {
	instructions := s.deps.Instructions.Load(ctx, sess.Header.Root)
	for _, notice := range instructions.Notices {
		if err := s.deps.Sink.Emit(domain.Event{Kind: domain.EventNotice, Text: notice}); err != nil {
			return nil, fmt.Errorf("writing output: %w", err)
		}
	}
	if settings.Web && !conversation.WebCanChange(liveHistory(sess.State), webAtStart(sess), true) {
		if err := s.deps.Sink.Emit(domain.Event{Kind: domain.EventNotice, Text: domain.WebStaysOffNotice}); err != nil {
			return nil, fmt.Errorf("writing output: %w", err)
		}
	}
	changed, notices := toolsSince(sess.Header.Tools, sess.workspace.Tools.Specs())
	for _, notice := range notices {
		if err := s.deps.Sink.Emit(domain.Event{Kind: domain.EventNotice, Text: notice}); err != nil {
			return nil, fmt.Errorf("writing output: %w", err)
		}
	}
	outputFolder, err := s.deps.Outputs.OutputFolder(sess.Header.SessionID)
	if err != nil {
		return nil, err
	}
	runner := NewRunner(Deps{
		Provider: settings.Client,
		Tools:    sess.workspace.Tools,
		Approver: approver,
		Asker:    settings.Asker,
		Sink:     s.deps.Sink,
		Journal:  sess.Journal,
		Hooks:    sess.workspace.HookRunner,
		Outputs:  s.deps.Outputs,

		Instructions: s.deps.Instructions,

		ExploreTools:    sess.workspace.ExploreTools,
		ExploreApprover: settings.ExploreApprover,
		Tracer:          s.deps.Tracer,

		Changes:            s.deps.Changes,
		Commits:            s.deps.Commits,
		ReviewTools:        sess.workspace.ReviewTools,
		ReviewPrompts:      s.deps.ReviewPrompts,
		ReviewInstructions: s.deps.ReviewInstructions,
		FindingsTool:       s.deps.FindingsTool,
		Reviews:            s.deps.Reviews,
		AgentTools:         sess.workspace.AgentTools,
		AgentFiles:         sess.workspace.AgentFiles,
		Notes:              s.deps.Notes,
		Watch:              sess.workspace.Watch,
		Snapshots:          s.snapshots(sess.Header),
		OtherSessions:      func(from, to time.Time) ([]string, error) { return s.deps.Sessions.RanDuring(sess.Header, from, to) },
		BuilderTools:       sess.workspace.BuilderTools,
		BuilderNotes:       sess.workspace.BuilderNotes,
		Filters:            s.deps.Filters,
		Checks:             s.deps.Checks,
		DoorCommands:       sess.workspace.DoorCommands,
		Sanitizer:          s.deps.Sanitizer,
		TypedText:          s.deps.TypedText,
	}, Config{
		Model:                 sess.Info.Model,
		ExploreModel:          settings.ExploreModel,
		System:                sess.Header.System,
		MaxOutputTokens:       settings.MaxOutputTokens,
		Limits:                settings.Limits,
		ChecksMustFinish:      settings.ChecksMustFinish,
		SessionID:             sess.Header.SessionID,
		SessionRoot:           sess.Header.Root,
		RootSpellings:         sess.workspace.RootSpellings,
		SavedOutput:           outputFolder,
		Web:                   settings.Web,
		WebDeclared:           webAtStart(sess),
		ToldBefore:            sess.State.ToldBefore,
		DropThinking:          sess.State.DropThinking,
		Hooks:                 sess.workspace.Hooks,
		ResendInterruptedOnce: s.cfg.ResendInterruptedOnce,
		Tools:                 sess.Header.Tools,
		ChangedTools:          changed,
		History:               sess.State.History,
		AskAgain:              sess.State.Unknown,
		Instructions:          instructions,
		SentInstructions:      sentInstructions(sess.State.Instructions),
		Skills:                sess.Skills.List,
		ResendBlocks:          sess.State.NoUserMessageSinceCompaction,
		ResendNotes:           len(sess.State.History) > 0 && !sess.State.NoUserMessageSinceCompaction,
		Autopilot:             settings.Autopilot,
		ReadOnly:              settings.ReadOnly,
		LeftReadOnly:          sess.LeftReadOnly,
		LastEnd:               sess.State.LastEnd,
		ContextUsed:           sess.State.Context,
		ContextFrom:           sess.State.ContextFrom,
		Effort:                sess.State.Effort,
		PendingReview:         pendingReview(sess.State.PendingReview),
		PendingAgents:         agentAnswers(sess.State.PendingAgents),
		PendingUndo:           sess.State.PendingUndo,
		Undoable:              sess.State.Undoable,
		Undone:                sess.State.Undone,
		PassedOver:            sess.State.PassedOver,
		ReviewRan:             sess.State.ReviewRan,
		Worked:                sess.State.Worked,
		EarlierPrompts:        typedPrompts(sess.State, s.deps.TypedText),
		HiddenKeys:            s.cfg.HiddenKeys,
		WaysOn:                s.cfg.WaysOn,
		ResumeCommand:         s.cfg.ResumeCommand(sess.Header.SessionID),
		Extensions:            sess.workspace.Extensions,
		Builder:               settings.Builder,
		LeftBuilder:           sess.LeftBuilder,
		BuilderState:          sess.State.Builder,
		BuilderFresh:          sess.State.BuilderFresh,
		BuilderUndo:           sess.State.BuilderUndo,
		LastActivity:          sess.LastActivity,
		Forked:                sess.Forked,
		LastPolicy:            sess.State.Policy,
	})
	runner.warmSnapshots(ctx)
	return runner, nil
}

func webAtStart(sess Session) bool {
	return conversation.WebAtStart(sess.State.History, sess.Header.Web == conversation.WebTurnedOn)
}

func liveHistory(state session.Resumed) []conversation.Message {
	return state.History[min(state.ContextFrom, len(state.History)):]
}

func (s *Sessions) snapshots(h session.Header) sessionports.Snapshots {
	if s.deps.Snapshots == nil {
		return nil
	}
	return s.deps.Snapshots.For(h.SessionID, h.Root)
}

func typedPrompts(state session.Resumed, typedText func(string) string) []string {
	var out []string
	for i, msg := range state.History {
		if _, ok := state.FromZest[i]; ok || msg.Role != conversation.RoleUser {
			continue
		}
		text, ok := state.Typed[i]
		if !ok {
			text = session.StripBlocks(msg.Text(), typedText)
		}
		if line := domain.ReviewPromptLine(text, len(msg.Images())); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func (s *Sessions) session(h session.Header, model string, ws ports.Workspace, journal sessionports.Journal, state session.Resumed) Session {
	return Session{
		Header: h,
		Info: domain.SessionInfo{
			ID:           h.SessionID,
			Model:        model,
			Provider:     h.Provider,
			Root:         h.Root,
			ZestVersion:  s.cfg.ZestVersion,
			ShellPath:    ws.ShellPath,
			ShellVersion: ws.ShellVersion,
		},
		Skills:        ws.Skills,
		SkillCommands: ws.SkillCommands,
		Agents:        ws.Agents,
		Hooks:         ws.Hooks,
		Journal:       journal,
		State:         state,
		workspace:     ws,
	}
}

func pendingReview(report string) string {
	if report == "" {
		return ""
	}
	return domain.ReviewAttachment(report, "")
}

func agentAnswers(saved []session.AgentAnswer) []domain.AgentAnswer {
	answers := make([]domain.AgentAnswer, 0, len(saved))
	for _, a := range saved {
		answers = append(answers, domain.AgentAnswer(a))
	}
	return answers
}

func NewSessionID(now time.Time) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}

func sentInstructions(recorded []session.InstructionsSent) []domain.InstructionsSent {
	sent := make([]domain.InstructionsSent, 0, len(recorded))
	for _, r := range recorded {
		s := domain.InstructionsSent{Folders: r.Folders, Block: r.Block}
		for _, f := range r.Files {
			s.Files = append(s.Files, domain.InstructionFile{Path: f.Path, Bytes: f.Bytes})
		}
		sent = append(sent, s)
	}
	return sent
}
