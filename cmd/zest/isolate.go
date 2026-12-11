package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/shells/container"
	"github.com/bezmoradi/zest/internal/adapters/shells/local"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	isolatedDetail      = "commands run in a container under --isolate"
	isolateFlagUsage    = "run each bash command without asking, in a new Docker or Podman container that sees only this folder and has no network"
	isolateNoticeFormat = "--isolate is on: each command runs without asking, in a new %s container from %s with no network that sees only this folder; it can still change or delete any file here, and there is no undo, so commit or stash first."
	isolateRefusal      = "can't start isolated: %w; commands never run on this machine instead"
)

type isolateOptions struct {
	isolate    bool
	isolateSet bool
	image      string
}

func (iso isolateOptions) settle(cfg configs.Config) isolateOptions {
	if !iso.isolateSet {
		iso.isolate = cfg.ShellRunner == configs.RunnerContainer
	}
	iso.image = cfg.IsolateImage
	return iso
}

func commandEnv(cfg configs.Config) []string {
	return execution.ChildEnv(os.Environ(), cfg.APIKeyEnv, configs.DefaultAPIKeyEnv)
}

func selectShell(ctx context.Context, iso isolateOptions, cfg configs.Config, root string, kills *killSwitch, notice io.Writer) (shell, error) {
	if !iso.isolate {
		return newShell(ctx, cfg, root, kills)
	}
	host := local.New(local.Config{Executable: cfg.Shell, SessionRoot: root})
	kills.add(host.KillActive)
	if _, err := host.Describe(ctx); err != nil {
		return shell{}, fmt.Errorf(isolateRefusal, fmt.Errorf("finding the shell that starts the container client: %w", err))
	}
	guarded, err := isolateGuarded(cfg.Paths)
	if err != nil {
		return shell{}, fmt.Errorf(isolateRefusal, err)
	}
	runner, err := container.Start(ctx, container.Config{
		Image:       iso.image,
		SessionRoot: root,
		Env:         commandEnv(cfg),
		Host:        host,
		Guarded:     guarded,
	})
	if err != nil {
		return shell{}, fmt.Errorf(isolateRefusal, err)
	}
	kills.add(runner.KillActive)
	info, err := runner.Describe(ctx)
	if err != nil {
		return shell{}, fmt.Errorf(isolateRefusal, err)
	}
	if notice != nil {
		_, _ = fmt.Fprintf(notice, "zest: %s\n", isolateNotice(runner.Runtime().Flavor.String(), runner.Image()))
	}
	return shell{runner: runner, info: info}, nil
}

func isolateGuarded(paths configs.Paths) ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("finding your home folder, which isolated commands must not reach: %w", err)
	}
	guarded := append(zestFolders(paths), home)
	if real, ok := realPath(home); ok && real != home {
		guarded = append(guarded, real)
	}
	return guarded, nil
}

func isolateNotice(runtime, image string) string {
	return fmt.Sprintf(isolateNoticeFormat, runtime, image)
}

func isolateNotices(iso isolateOptions) []string {
	if !iso.isolate {
		return nil
	}
	return []string{isolateNotice("Docker or Podman", iso.image)}
}

func isolateInspector(iso isolateOptions, cfg configs.Config, root string, inner executionports.ProcessInspector) executionports.ProcessInspector {
	if !iso.isolate {
		return inner
	}
	return container.NewInspector(container.InspectorConfig{Inner: inner, SessionRoot: root, Env: commandEnv(cfg)})
}

func isolateApprover(iso isolateOptions, inner permissionports.Approver) permissionports.Approver {
	if !iso.isolate {
		return inner
	}
	return isolatedApprover{inner: inner}
}

type isolatedApprover struct {
	inner permissionports.Approver
}

func (a isolatedApprover) Decide(ctx context.Context, req permission.ApprovalRequest) (permission.Decision, error) {
	if req.Action.Kind != permission.ActionCommand || req.OutcomeUnknownRepeat {
		return a.inner.Decide(ctx, req)
	}
	return permission.Decision{Allowed: true, Source: permission.SourceIsolated, Detail: isolatedDetail}, nil
}

func promptOS(iso isolateOptions) string {
	if !iso.isolate {
		return runtime.GOOS
	}
	return "linux, inside a container (zest --isolate): each command runs in a new container that sees only the session root and has no network, so downloads fail and nothing outside the session root exists"
}
