package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/instructions/agentsmd"
	"github.com/bezmoradi/zest/internal/adapters/shells/local"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	conversationports "github.com/bezmoradi/zest/internal/core/conversation/ports"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
	sessionservices "github.com/bezmoradi/zest/internal/core/session/services"
)

func newSessionLifecycle(ctx context.Context, store sessionports.JournalStore, iso isolateOptions, cfg configs.Config, config func() configs.Config, logger contracts.Logger) *sessionservices.Sessions {
	return sessionservices.NewSessions(sessionservices.SessionsConfig{
		Store: store,
		Inspector: func(root string) executionports.ProcessInspector {
			return isolateInspector(iso, config, root, local.NewInspector())
		},
		Files:         newFileEditor(),
		Snapshots:     sessionSnapshots(cfg, config, logLeftFiles(ctx, logger)),
		RetentionDays: cfg.RetentionDays,
		Dropped: func(id string) {
			logger.Info(ctx, "session dropped, since it got no prompt or review", "session", id)
		},
	})
}

func findSession(sessions sessionports.Sessions, opts options, cfg configs.Config, cwd string) (sessionports.Opened, int, error) {
	opened, err := sessions.Find(session.FindRequest{
		ID:       opts.resume,
		Continue: opts.cont,
		Root:     cwd,
		Runner:   runnerChoice(opts.isolateOptions, cfg),
	})
	if err == nil {
		return opened, agentdomain.ExitSuccess, nil
	}
	err = withRunnerHint(err, cfg)
	_, fixed := errors.AsType[*session.FixedSettingError](err)
	if opts.cont && !fixed && !errors.Is(err, session.ErrNoneToContinue) {
		err = conversation.OwnErrorf("%w; `zest sessions list` shows the others, and `zest --resume <id>` opens one", err)
	}
	if fixed || errors.Is(err, session.ErrInvalidID) || errors.Is(err, session.ErrNotFound) || errors.Is(err, session.ErrNoneToContinue) {
		return sessionports.Opened{}, agentdomain.ExitUsage, usageOf(err)
	}
	return sessionports.Opened{}, agentdomain.ExitError, err
}

func runnerOf(iso isolateOptions) string {
	if iso.isolate {
		return session.RunnerContainer
	}
	return session.RunnerLocal
}

func runnerChoice(iso isolateOptions, cfg configs.Config) session.Choice {
	given := fmt.Sprintf("shell.runner = %q", cfg.ShellRunner)
	switch {
	case iso.isolateSet && iso.isolate:
		given = "`--isolate`"
	case iso.isolateSet:
		given = "`--isolate=false`"
	}
	return session.Choice{Value: runnerOf(iso), Given: given}
}

func withRunnerHint(err error, cfg configs.Config) error {
	fixed, ok := errors.AsType[*session.FixedSettingError](err)
	if !ok || fixed.Setting != session.SettingRunner {
		return err
	}
	switch {
	case fixed.Recorded == session.RunnerContainer:
		fixed.Hint = "start Zest with `--isolate` to resume it"
	case cfg.ShellRunner == configs.RunnerContainer:
		fixed.Hint = "start Zest with `--isolate=false` to resume it"
	default:
		fixed.Hint = "start Zest without `--isolate` to resume it"
	}
	return err
}

func sessionSettings(cfg configs.Config, client conversationports.Provider, autopilot, readOnly bool, iso isolateOptions) agentservices.SessionSettings {
	return agentservices.SessionSettings{
		Model:                cfg.Model,
		ExploreModel:         cfg.ExploreModel,
		BuilderModel:         cfg.BuilderModel,
		Provider:             cfg.Provider,
		Client:               client,
		MaxOutputTokens:      cfg.MaxOutputTokens,
		InstructionsMaxBytes: cfg.InstructionsMaxBytes,
		MaxCommandBytes:      cfg.MaxOutputBytes,
		Limits: agentdomain.Limits{
			MaxTurns:           cfg.MaxTurns,
			MaxToolCalls:       cfg.MaxToolCalls,
			MaxRunCostMicroUSD: cfg.MaxRunCostMicroUSD,
		},
		Runner:    runnerOf(iso),
		Snapshot:  snapshotSettings(cfg, autopilot, readOnly),
		Autopilot: autopilot,
		ReadOnly:  readOnly,
		Builder:   cfg.Builder,
		Web:       cfg.Web && len(client.WebTools()) > 0,

		OwnServer:  isServer(cfg),
		OneAtATime: isServer(cfg) && conversation.OnThisComputer(cfg.BaseURL),
	}
}

func newWorkspace(iso isolateOptions, sh shell, tools agentports.ToolRegistry) agentports.Workspace {
	return agentports.Workspace{Tools: tools, OS: promptOS(iso), ShellPath: sh.info.Path, ShellVersion: sh.info.Version}
}

type fixedWorkspace agentports.Workspace

var _ agentports.Workspaces = fixedWorkspace{}

func (w fixedWorkspace) For(context.Context, string) (agentports.Workspace, error) {
	return agentports.Workspace(w), nil
}

type instructionsFor struct {
	rules     instructionRules
	withLocal bool
}

var _ agentports.ProjectInstructions = instructionsFor{}

func sessionInstructions(paths configs.Paths) instructionsFor {
	return instructionsFor{rules: newInstructionRules(paths), withLocal: true}
}

func reviewerInstructions(paths configs.Paths) instructionsFor {
	return instructionsFor{rules: newInstructionRules(paths)}
}

func (i instructionsFor) Load(ctx context.Context, root string, maxBytes int) agentdomain.Instructions {
	return i.from(ctx, agentsmd.NewKept(configs.MaxInstructions), root, maxBytes)
}

func (i instructionsFor) from(ctx context.Context, files *agentsmd.Kept, root string, maxBytes int) agentdomain.Instructions {
	return projectInstructions(ctx, files, root, i.rules, instructions.Limits{WithLocal: i.withLocal, MaxBytes: maxBytes})
}

func (i instructionsFor) Folders(ctx context.Context, root string, folders []string, maxBytes, used int) agentdomain.Instructions {
	return folderInstructions(ctx, root, folders, used, i.rules, instructions.Limits{WithLocal: i.withLocal, MaxBytes: maxBytes})
}

const modelFlagSwitches = "; `--model` switches it to "

func modelFlagSwitch(info agentdomain.SessionInfo, flag string) (string, bool) {
	if flag == "" || flag == info.Model {
		return "", false
	}
	return fmt.Sprintf("session %s used the model %s"+modelFlagSwitches+"%s from the next request", info.ID, info.Model, flag), true
}

func providerRefused(h session.Header, cfg configs.Config, sanitizer contracts.Sanitizer) error {
	if h.Provider == cfg.Provider {
		return nil
	}
	name := sanitizer.Reveal(h.Provider)
	return usageOf(conversation.OwnErrorf("session %s uses the provider %s, and Zest is set to %s; run `zest config %s provider.name %s`, then open it again",
		sanitizer.Reveal(h.SessionID), name, sanitizer.Reveal(cfg.Provider), sanitizer.Reveal(configWords(cfg, "set")), name))
}

func otherProvider(h session.Header, cfg configs.Config, sanitizer contracts.Sanitizer) error {
	if h.Provider == cfg.Provider {
		return nil
	}
	name := sanitizer.Reveal(providerLabel(h.Provider))
	return usageOf(conversation.OwnErrorf("session %s is with %s, and the open one is with %s; choose %s in `/provider`, start a new session with `/new`, then open it again",
		sanitizer.Reveal(h.SessionID), name, sanitizer.Reveal(providerLabel(cfg.Provider)), name))
}

func rootGone(h session.Header, sanitizer contracts.Sanitizer) error {
	if _, err := os.Stat(h.Root); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return conversation.OwnErrorf("session %s belongs to the folder %s, which is gone; put the folder back there to go on with it, or run `zest` in another folder to start a new session",
		sanitizer.Reveal(h.SessionID), sanitizer.Reveal(h.Root))
}
