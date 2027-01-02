package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/ansi"
	"github.com/bezmoradi/zest/internal/adapters/shells/container"
	"github.com/bezmoradi/zest/internal/adapters/shells/local"
	"github.com/bezmoradi/zest/internal/adapters/tools"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

type shell struct {
	runner        executionports.ShellRunner
	info          execution.ShellInfo
	isolated      bool
	outsideRepo   string
	host          *local.Runner
	container     *container.Runner
	containerHost *local.Runner
	background    backgroundManager
	watcher       *bash.Watcher
	forget        []func()
	forgetShells  func()
}

type backgroundManager interface {
	executionports.BackgroundShells
	StopWith(id, why string) (execution.ShellOutput, error)
	StopAll() error
	KillAll() error
	Reserve(n int)
}

func (s shell) withBackground(kills *killSwitch) shell {
	s = s.freshBackground()
	s.forgetShells = s.registerBackground(kills)
	return s
}

func (s shell) registerBackground(kills *killSwitch) func() {
	if s.background == nil {
		return func() {}
	}
	return kills.add(s.background.KillAll)
}

func (s shell) freshBackground() shell {
	switch {
	case s.container != nil:
		s.background = container.NewBackground(s.container, local.NewBackground(s.containerHost, restoreTerminalOnPanic))
	case s.host != nil:
		s.background = local.NewBackground(s.host, restoreTerminalOnPanic)
	}
	return s
}

var startedShell = regexp.MustCompile(`^Started in the background as bg([0-9]{1,9}) `)

func (s shell) reserveShellIDs(entries []session.Entry) {
	if s.background == nil {
		return
	}
	highest := 0
	for _, e := range entries {
		text := ""
		switch {
		case e.Type == session.RecordToolRequested && e.Action.Kind == session.ActionShell:
			text = strings.TrimPrefix(e.Action.ShellID, "bg")
		case e.Type == session.RecordToolCompleted:
			if m := startedShell.FindStringSubmatch(e.Result.Content); m != nil {
				text = m[1]
			}
		}
		if n, err := strconv.Atoi(text); err == nil {
			highest = max(highest, n)
		}
	}
	s.background.Reserve(highest)
}

func (s shell) checkLeftovers(ctx context.Context, entries []session.Entry) error {
	if s.container == nil {
		return nil
	}
	var calls []string
	for _, e := range entries {
		if e.CallID != "" {
			calls = append(calls, e.CallID)
		}
	}
	if err := s.container.CheckLeftovers(ctx, calls); err != nil {
		return fmt.Errorf(isolateRefusal, err)
	}
	return nil
}

func (s shell) release() {
	s.releaseRunner()
	if s.forgetShells != nil {
		s.forgetShells()
	}
}

func (s shell) releaseRunner() {
	for _, forget := range s.forget {
		forget()
	}
}

func (s shell) keepsShellsOf(old shell) shell {
	s.background, s.watcher, s.forgetShells = old.background, old.watcher, old.forgetShells
	return s
}

func (s shell) startsShells() {
	if manager, ok := s.background.(*local.Background); ok {
		manager.Use(s.host)
	}
}

func (s shell) backgroundShells() executionports.BackgroundShells {
	if s.background == nil {
		return nil
	}
	return s.background
}

func (s shell) stopBackground() (int, error) {
	if s.background == nil {
		return 0, nil
	}
	running := 0
	for _, b := range s.background.List() {
		if b.Running {
			running++
		}
	}
	if err := s.background.StopAll(); err != nil {
		return 0, fmt.Errorf("stopping the background shells: %w", err)
	}
	return running, nil
}

func stoppedShells(n int) string {
	if n == 1 {
		return "stopped 1 background shell"
	}
	return fmt.Sprintf("stopped %d background shells", n)
}

func unusableShell(err error) error {
	return conversation.OwnErrorf("%s: %w; Zest runs commands with bash: install it, or name one with `zest config set %s <path>`", shellKey, err, shellKey)
}

func locateShell(executable, root string) error {
	if err := local.New(local.Config{Executable: executable, SessionRoot: root}).Locate(); err != nil {
		return unusableShell(err)
	}
	return nil
}

func checkShell(ctx context.Context, executable string) error {
	root, err := sessionRoot()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	runner := local.New(local.Config{Executable: executable, SessionRoot: root})
	if err := runner.CheckBash(ctx); err != nil {
		return unusableShell(err)
	}
	return nil
}

func newShell(ctx context.Context, cfg configs.Config, root string, kills *killSwitch, logger contracts.Logger) (shell, error) {
	runner := local.New(local.Config{Executable: cfg.Shell, SessionRoot: root, Warn: logger.Warn, Secrets: hiddenKeys(ctx, cfg), SecretMark: agentdomain.HiddenKey, Escapes: ansi.NextInEscape})
	forget := kills.add(runner.KillActive)
	info, err := runner.Describe(ctx)
	if err != nil {
		forget()
		return shell{}, unusableShell(err)
	}
	return shell{runner: runner, info: info, host: runner, forget: []func(){forget}}, nil
}

func newTools(ctx context.Context, cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer, saved *savedOutputFolder, extensions startedExtensions) (agentports.ToolRegistry, error) {
	registry := tools.NewRegistry()
	bashCfg := bashConfig(cfg, root, sh, sanitizer)
	bashCfg.EditTool = true
	if err := registry.Register(bash.New(bashCfg)); err != nil {
		return nil, err
	}
	if err := registry.Register(newEditTool(root, sanitizer, cfg.Paths)); err != nil {
		return nil, err
	}
	readers, err := newReaders(ctx, cfg, root, sh, sanitizer, saved, saved.ofMain)
	if err != nil {
		return nil, err
	}
	for _, tool := range readers {
		if err := registry.Register(tool); err != nil {
			return nil, err
		}
	}
	if err := addCommandTools(registry, cfg, root, sh, sanitizer); err != nil {
		return nil, err
	}
	if err := extensions.register(registry, hiddenKeys(ctx, cfg), sanitizer); err != nil {
		return nil, err
	}
	return registry, nil
}

func commandEnv(cfg configs.Config) []string {
	env := execution.ChildEnv(os.Environ(), keyVariables(cfg)...)
	return execution.WithoutValues(env, keysRead.inProse())
}

func childEnv(config func() configs.Config) func() []string {
	return func() []string { return commandEnv(config()) }
}

func bashConfig(cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer) bash.Config {
	return bash.Config{
		Runner:         sh.runner,
		Sanitizer:      sanitizer,
		SessionRoot:    root,
		Env:            commandEnv(cfg),
		Timeout:        cfg.ShellTimeout,
		MaxOutputBytes: cfg.MaxOutputBytes,
		ShellPath:      sh.info.Path,
		ShellVersion:   sh.info.Version,
		Background:     sh.backgroundShells(),
	}
}

func stopAllBackground(shells []shell) (int, error) {
	total := 0
	var errs []error
	for _, sh := range shells {
		stopped, err := sh.stopBackground()
		total += stopped
		errs = append(errs, err)
	}
	return total, errors.Join(errs...)
}
