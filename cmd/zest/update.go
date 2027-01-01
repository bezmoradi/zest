package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/adapters/releases/executable"
	"github.com/bezmoradi/zest/internal/adapters/releases/github"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	releasedomain "github.com/bezmoradi/zest/internal/core/releases/domain"
	releaseservices "github.com/bezmoradi/zest/internal/core/releases/services"
)

const installCommand = "curl -fsSL https://github.com/bezmoradi/zest/releases/latest/download/install.sh | sh"

var errUpdateInCI = conversation.OwnErrorf("`zest update` doesn't run when CI or GITHUB_ACTIONS is set; install a release with the install script instead")

func newUpdateCommand(stdout, stderr io.Writer, exitCode *int) *cobra.Command {
	return &cobra.Command{
		Use:   "update",
		Short: "Replace this zest with the newest release, if there is one",
		Args:  exactArgs(0, "`zest update` takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			notify := func(notice string) error {
				_, err := fmt.Fprintln(stderr, notice)
				return err
			}
			done, err := updateZest(cmd.Context(), os.Getenv, notify, notify)
			if err != nil {
				_, usage := errors.AsType[usageError](err)
				switch {
				case usage || errors.Is(err, errUpdateInCI):
					*exitCode = agentdomain.ExitUsage
				case cmd.Context().Err() != nil:
					*exitCode = agentdomain.ExitInterrupted
				default:
					*exitCode = agentdomain.ExitError
				}
				return err
			}
			_, err = fmt.Fprintln(stdout, done.Text)
			return err
		},
	}
}

func updateZest(ctx context.Context, getenv func(string) string, notify, progress func(string) error) (tui.UpdateOutcome, error) {
	if inCI(getenv) {
		return tui.UpdateOutcome{}, errUpdateInCI
	}
	current, ok := releasedomain.ParseVersion(zestVersion)
	if !ok {
		return tui.UpdateOutcome{}, conversation.OwnErrorf("this zest reports %s in place of a version, so `zest update` can't compare it with a release. Install the newest release with the install command instead:\n  %s", zestVersion, installCommand)
	}
	rawURL, override := releaseSourceURL(getenv)
	source, err := github.New(rawURL)
	if err != nil {
		return tui.UpdateOutcome{}, usageError{fmt.Sprintf("%s: %v", releasesURLEnv, err)}
	}
	assets, err := github.NewAssets(rawURL)
	if err != nil {
		return tui.UpdateOutcome{}, usageError{fmt.Sprintf("%s: %v", releasesURLEnv, err)}
	}
	if override != "" {
		if err := notify(releaseSourceNotice(override)); err != nil {
			return tui.UpdateOutcome{}, err
		}
	}
	sanitizer := newSanitizer()
	running, err := os.Executable()
	if err != nil {
		return tui.UpdateOutcome{}, errors.New(sanitizer.Reveal("can't find the zest that runs: " + err.Error()))
	}
	program, err := executable.New(running)
	if err != nil {
		return tui.UpdateOutcome{}, errors.New(sanitizer.Reveal("can't find the zest that runs: " + err.Error()))
	}
	arch, err := hostArch()
	if err != nil {
		return tui.UpdateOutcome{}, errors.New(sanitizer.Reveal(err.Error()))
	}
	platform := releasedomain.Platform{OS: runtime.GOOS, Arch: arch}
	outcome, err := releaseservices.NewUpdater(source, assets, program, current, platform).Update(ctx, func(latest releasedomain.Version) error {
		return progress(fmt.Sprintf("downloading Zest %s", latest))
	})
	switch {
	case errors.Is(err, releasedomain.ErrNotWritable):
		return tui.UpdateOutcome{}, conversation.OwnErrorf("can't write in %s, so `zest update` can't replace %s (%s). Install Zest %s with the install command instead:\n  %s",
			sanitizer.Reveal(program.Folder()), sanitizer.Reveal(program.Path()), sanitizer.Reveal(pathFailure(err)), outcome.Latest, installCommand)
	case err != nil && ctx.Err() != nil:
		return tui.UpdateOutcome{}, fmt.Errorf("the update was stopped; %s wasn't changed", sanitizer.Reveal(program.Path()))
	case err != nil:
		return tui.UpdateOutcome{}, fmt.Errorf("%s; %s wasn't changed", sanitizer.Reveal(updateFailure(err)), sanitizer.Reveal(program.Path()))
	case !outcome.Newer:
		return tui.UpdateOutcome{Text: fmt.Sprintf("Zest %s is up to date (the latest release is %s).", outcome.Current, outcome.Latest)}, nil
	}
	return tui.UpdateOutcome{Text: fmt.Sprintf("Updated %s from %s to %s; the new version runs from the next start.", sanitizer.Reveal(program.Path()), outcome.Current, outcome.Latest), Installed: outcome.Latest.String()}, nil
}

func updateFailure(err error) string {
	lost, ok := errors.AsType[*github.ConnectionError](err)
	if !ok {
		return err.Error()
	}
	before, _ := strings.CutSuffix(err.Error(), lost.Error())
	return before + wire.ConnectionFailure(lost.Err)
}

func pathFailure(err error) string {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return pathErr.Err.Error()
	}
	return err.Error()
}
