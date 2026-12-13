package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

type SessionDeps struct {
	Sessions     sessionports.Sessions
	Workspaces   ports.Workspaces
	Instructions ports.ProjectInstructions
	Provider     conversationports.Provider
	Sink         ports.EventSink
	Outputs      sessionports.OutputStore
	Tracer       ports.Tracer
}

type SessionConfig struct {
	ZestVersion           string
	ResendInterruptedOnce bool
	AcceptEditsFlag       bool
}

type SessionSettings struct {
	Model               string
	Provider            string
	MaxOutputTokens     int
	Limits              domain.Limits
	OutputCapBytes      int
	Runner              string
	EvalOff             []string
	Snapshot            []session.Setting
	ReadInstructions    bool
	StopRepeats         bool
	ContinueOutputLimit bool
	SummarizeAtLimit    bool
	ReadTool            bool
	ExploreApprover     permissionports.Approver
}

type Session struct {
	Header        session.Header
	Info          domain.SessionInfo
	Skills        domain.Skills
	SkillCommands ports.SkillCommands
	Hooks         []domain.Hook
	Journal       sessionports.Journal
	State         session.Resumed
	Recovery      session.RecoveryReport
	workspace     ports.Workspace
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
	id, err := newSessionID(started)
	if err != nil {
		return Session{}, err
	}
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
		EvalOff:       settings.EvalOff,
		System: domain.SystemPrompt(domain.PromptFacts{
			OS:             ws.OS,
			ShellPath:      ws.ShellPath,
			ShellVersion:   ws.ShellVersion,
			SessionRoot:    root,
			StartedAt:      started,
			OutputCapBytes: settings.OutputCapBytes,
		}),
		Tools: ws.Tools.Specs(),
	}
	snapshot := append(slices.Clone(settings.Snapshot), session.Setting{Name: "accept_edits", Value: strconv.FormatBool(s.cfg.AcceptEditsFlag)})
	journal, err := s.deps.Sessions.Create(header, snapshot)
	if err != nil {
		return Session{}, err
	}
	return s.session(header, header.Model, ws, journal, session.Resumed{}), nil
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
	return resumed, nil
}

func (s *Sessions) Runner(ctx context.Context, sess Session, settings SessionSettings, approver permissionports.Approver) (*Runner, error) {
	instructions := ""
	if settings.ReadInstructions {
		var err error
		if instructions, err = s.deps.Instructions.Load(ctx, sess.Header.Root); err != nil {
			return nil, err
		}
	}
	outputFolder, err := s.deps.Outputs.OutputFolder(sess.Header.SessionID)
	if err != nil {
		return nil, err
	}
	return NewRunner(Deps{
		Provider: s.deps.Provider,
		Tools:    sess.workspace.Tools,
		Approver: approver,
		Sink:     s.deps.Sink,
		Journal:  sess.Journal,
		Hooks:    sess.workspace.HookRunner,
		Outputs:  s.deps.Outputs,

		ExploreTools:    sess.workspace.ExploreTools,
		ExploreApprover: settings.ExploreApprover,
		Tracer:          s.deps.Tracer,
	}, Config{
		Model:                 sess.Info.Model,
		System:                sess.Header.System,
		MaxOutputTokens:       settings.MaxOutputTokens,
		Limits:                settings.Limits,
		SessionID:             sess.Header.SessionID,
		SessionRoot:           sess.Header.Root,
		SavedOutput:           outputFolder,
		ReadTool:              settings.ReadTool,
		Hooks:                 sess.workspace.Hooks,
		ResendInterruptedOnce: s.cfg.ResendInterruptedOnce,
		ContinueOutputLimit:   settings.ContinueOutputLimit,
		SummarizeAtLimit:      settings.SummarizeAtLimit,
		Tools:                 sess.Header.Tools,
		History:               sess.State.History,
		AskAgain:              sess.State.Unknown,
		Instructions:          instructions,
		Skills:                sess.Skills.List,
		ResendBlocks:          sess.State.NoUserMessageSinceCompaction,
		AcceptEdits:           sess.State.AcceptEdits,
		AcceptEditsFlag:       s.cfg.AcceptEditsFlag,
		LastEnd:               sess.State.LastEnd,
		StopRepeats:           settings.StopRepeats,
		ContextUsed:           sess.State.Context,
		ContextFrom:           sess.State.ContextFrom,
	}), nil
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
		Hooks:         ws.Hooks,
		Journal:       journal,
		State:         state,
		workspace:     ws,
	}
}

func newSessionID(now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("making a session ID: %w", err)
	}
	return now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b[:]), nil
}
