package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/shells/container"
	"github.com/bezmoradi/zest/internal/adapters/shells/local"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	isolateFlagUsage    = "auto-run commands in an offline container of this folder"
	isolateNoticeFormat = "--isolate is on: each command runs without asking, in a new %s container from %s with no network that sees only this folder; it can still change or delete any file here, and /undo takes back only changes to files git doesn't ignore, so commit or stash first."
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

func selectShell(ctx context.Context, iso isolateOptions, cfg configs.Config, root string, kills *killSwitch, notice io.Writer, logger contracts.Logger) (shell, error) {
	if !iso.isolate {
		return newShell(ctx, cfg, root, kills, logger)
	}
	host := local.New(local.Config{Executable: cfg.Shell, SessionRoot: root, Warn: logger.Warn, Secrets: hiddenKeys(ctx, cfg), SecretMark: agentdomain.HiddenKey})
	sh := shell{isolated: true, forget: []func(){kills.add(host.KillActive)}}
	runner, err := startContainer(ctx, iso, cfg, root, host)
	if err != nil {
		sh.release()
		return shell{}, err
	}
	sh.forget = append(sh.forget, kills.add(runner.KillActive))
	if sh.info, err = runner.Describe(ctx); err != nil {
		sh.release()
		return shell{}, fmt.Errorf(isolateRefusal, err)
	}
	sh.runner = runner
	sh.container, sh.containerHost = runner, host
	processExtensions().Isolate(root, runner.ReadOnlyPaths())
	if notice != nil {
		if err := printNotice(notice, isolateNotice(runner.Runtime().Flavor.String(), runner.Image())); err != nil {
			sh.release()
			return shell{}, err
		}
	}
	return sh, nil
}

func isolateExit(err error) int {
	if _, refused := errors.AsType[*container.RefusalError](err); refused {
		return agentdomain.ExitUsage
	}
	return agentdomain.ExitError
}

func startContainer(ctx context.Context, iso isolateOptions, cfg configs.Config, root string, host *local.Runner) (*container.Runner, error) {
	if _, err := host.Describe(ctx); err != nil {
		return nil, fmt.Errorf(isolateRefusal, fmt.Errorf("finding the shell that starts the container client: %w", err))
	}
	guarded, err := isolateGuarded(cfg.Paths)
	if err != nil {
		return nil, fmt.Errorf(isolateRefusal, err)
	}
	runner, err := container.Start(ctx, container.Config{
		Image:       iso.image,
		SessionRoot: root,
		Env:         commandEnv(cfg),
		Host:        host,
		Guarded:     guarded,
		Private:     zestFolders(cfg.Paths),
		Shared:      sharedFolders(os.Getenv),
		StateDir:    cfg.Paths.State,
	})
	if err != nil {
		return nil, fmt.Errorf(isolateRefusal, err)
	}
	return runner, nil
}

func isolateGuarded(paths configs.Paths) ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("finding your home folder, which isolated commands must not reach: %w", err)
	}
	guarded := append(zestFolders(paths), home)
	if real, ok := contain.RealPath(home); ok && real != home {
		guarded = append(guarded, real)
	}
	return guarded, nil
}

func sharedFolders(getenv func(string) string) []string {
	folders := []string{"/tmp", "/var/tmp", "/run/user/" + strconv.Itoa(os.Getuid())}
	for _, name := range []string{"TMPDIR", "XDG_RUNTIME_DIR"} {
		if dir := getenv(name); dir != "" {
			folders = append(folders, dir)
		}
	}
	var out []string
	for _, dir := range folders {
		out = append(out, dir)
		if real, ok := contain.RealPath(dir); ok && real != dir {
			out = append(out, real)
		}
	}
	return out
}

func isolateNotice(runtime, image string) string {
	return fmt.Sprintf(isolateNoticeFormat, runtime, image)
}

func (sh shell) isolateNotices() []string {
	if sh.container == nil {
		return nil
	}
	return []string{isolateNotice(sh.container.Runtime().Flavor.String(), sh.container.Image())}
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
	return container.NewApprover(inner)
}

func promptOS(iso isolateOptions) string {
	if !iso.isolate {
		return runtime.GOOS
	}
	return "linux, inside a container (zest --isolate): each command runs in a new container that sees only the session root and has no network, so downloads fail and nothing outside the session root exists"
}
