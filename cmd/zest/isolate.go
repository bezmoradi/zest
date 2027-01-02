package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/sanitizers/ansi"
	"github.com/bezmoradi/zest/internal/adapters/shells/container"
	"github.com/bezmoradi/zest/internal/adapters/shells/local"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	isolateFlagUsage    = "auto-run commands in an offline container of this folder"
	isolateNoticeFormat = "`--isolate` is on: commands run without asking in a %s container, with no network and only this folder; they can change files here and read .env; `/undo` can't bring back files git ignores"
	pullingFormat       = "the image %s isn't on this machine, so %s downloads it now; a large one takes minutes, and Ctrl+C stops it."
	outsideRepoHint     = "which commands under `--isolate` can't see, so git commands on that repository fail."
	outsideRepoFormat   = "this folder's git repository is outside it, at %s, " + outsideRepoHint
	isolateRefusal      = "can't start isolated: %w; commands never run on this machine instead"
)

var isolateHints = []string{"`--isolate` is on: ", "; `/undo` can't bring back files git ignores", outsideRepoHint}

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

func (iso isolateOptions) resumeFlags(cfg configs.Config) string {
	flags, configured := configFlag(cfg), cfg.ShellRunner == configs.RunnerContainer
	switch {
	case iso.isolate == configured:
		return flags
	case iso.isolate:
		return flags + "--isolate "
	}
	return flags + "--isolate=false "
}

func (iso isolateOptions) resumeCommandOf(cfg configs.Config) func(id string) string {
	flags := iso.resumeFlags(cfg)
	return func(id string) string { return "`" + resumeCommand(flags, id) + "`" }
}

func resumeCommand(flags, id string) string {
	return "zest " + flags + "--resume " + id
}

func selectShell(ctx context.Context, iso isolateOptions, config func() configs.Config, root string, kills *killSwitch, tell func(string) error, logger contracts.Logger) (shell, error) {
	cfg := config()
	if !iso.isolate {
		return newShell(ctx, cfg, root, kills, logger)
	}
	host := local.New(local.Config{Executable: cfg.Shell, SessionRoot: root, Warn: logger.Warn, Secrets: hiddenKeys(ctx, cfg), SecretMark: agentdomain.HiddenKey, Escapes: ansi.NextInEscape})
	sh := shell{isolated: true, forget: []func(){kills.add(host.KillActive)}}
	runner, err := startContainer(ctx, iso, config, root, host, tell)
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
	if sh.outsideRepo, err = runner.OutsideRepository(); err != nil {
		sh.release()
		return shell{}, fmt.Errorf(isolateRefusal, err)
	}
	processExtensions().Isolate(root, runner.ReadOnlyPaths())
	return sh, nil
}

func isolateExit(err error) int {
	if _, refused := errors.AsType[*container.RefusalError](err); refused {
		return agentdomain.ExitUsage
	}
	return agentdomain.ExitError
}

func startContainer(ctx context.Context, iso isolateOptions, config func() configs.Config, root string, host *local.Runner, tell func(string) error) (*container.Runner, error) {
	cfg := config()
	if _, err := host.Describe(ctx); err != nil {
		return nil, fmt.Errorf(isolateRefusal, unusableShell(err))
	}
	guarded, err := isolateGuarded(cfg.Paths)
	if err != nil {
		return nil, fmt.Errorf(isolateRefusal, err)
	}
	runner, err := container.Start(ctx, container.Config{
		Image:       iso.image,
		SessionRoot: root,
		Env:         childEnv(config),
		Host:        host,
		Guarded:     guarded,
		Private:     zestFolders(cfg.Paths),
		Shared:      sharedFolders(os.Getenv),
		StateDir:    cfg.Paths.State,
		Pulling: func(runtime, image string) error {
			return tell(fmt.Sprintf(pullingFormat, image, runtime))
		},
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
	return append(zestFolders(paths), contain.Spellings(home)...), nil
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
		out = append(out, contain.Spellings(dir)...)
	}
	return out
}

func (sh shell) isolateNotices(sanitizer contracts.Sanitizer) []string {
	if sh.container == nil {
		return nil
	}
	notice := fmt.Sprintf(isolateNoticeFormat, sh.container.Runtime().Flavor.String())
	return append([]string{notice}, sh.outsideRepoNotices(sanitizer)...)
}

func (sh shell) outsideRepoNotices(sanitizer contracts.Sanitizer) []string {
	if sh.outsideRepo == "" {
		return nil
	}
	return []string{fmt.Sprintf(outsideRepoFormat, sanitizer.Reveal(sh.outsideRepo))}
}

func isolateInspector(iso isolateOptions, config func() configs.Config, root string, inner executionports.ProcessInspector) executionports.ProcessInspector {
	if !iso.isolate {
		return inner
	}
	return container.NewInspector(container.InspectorConfig{Inner: inner, SessionRoot: root, Env: childEnv(config)})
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
	return "linux, inside a container (`zest --isolate`): each command runs in a new container that sees only the session root and has no network, so downloads fail and nothing outside the session root exists; nothing outside a command's container reaches a server started in it, neither the user's browser nor another command, so run a server and what uses it in one command, and never tell the user to open its address; every .git in it is read-only, so a commit, a checkout or a stash fails: leave those to the user; never install or reinstall packages, such as with npm install, npm ci or pip install: the download fails, and a clean install first deletes the packages the project already has, which `/undo` can't bring back when git ignores them, so tell the user which package is missing instead"
}
