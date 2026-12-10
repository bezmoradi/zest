package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/releases/github"
	"github.com/bezmoradi/zest/internal/adapters/releases/stampfile"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
	releasedomain "github.com/bezmoradi/zest/internal/core/releases/domain"
	releaseservices "github.com/bezmoradi/zest/internal/core/releases/services"
)

const (
	releasesURLEnv  = "ZEST_RELEASES_URL"
	releasesPageURL = "https://github.com/bezmoradi/zest/releases/tag/"
)

var releaseCheckOffEnv = []string{"CI", "GITHUB_ACTIONS"}

type releaseCheck struct {
	cancel context.CancelFunc
	done   chan struct{}
	notice string
	source string
}

func releaseNotice(outcome releasedomain.Outcome) string {
	latest := outcome.Latest.String()
	return fmt.Sprintf("Zest %s is available (you have %s): %s%s", latest, outcome.Current.String(), releasesPageURL, latest)
}

func releaseCheckEnabled(getenv func(string) string) bool {
	for _, name := range releaseCheckOffEnv {
		if getenv(name) != "" {
			return false
		}
	}
	return true
}

func noReleaseCheck() *releaseCheck {
	check := &releaseCheck{cancel: func() {}, done: make(chan struct{})}
	close(check.done)
	return check
}

func startReleaseCheck(ctx context.Context, getenv func(string) string, configFile string) *releaseCheck {
	current, ok := releasedomain.ParseVersion(VERSION)
	cfg, err := loadConfig(configFile)
	if !ok || err != nil || !cfg.UpdatesCheck || !releaseCheckEnabled(getenv) {
		return noReleaseCheck()
	}
	rawURL := github.LatestURL
	override := getenv(releasesURLEnv)
	if override != "" {
		rawURL = override
	}
	logger, closeLog := newLogger(cfg.Paths, io.Discard)
	source, err := github.New(rawURL)
	if err != nil {
		logger.Warn(ctx, "release check failed", "error", err.Error())
		closeLog()
		return noReleaseCheck()
	}
	check := &releaseCheck{done: make(chan struct{})}
	if override != "" {
		check.source = fmt.Sprintf("using the release source %s (from %s)", newSanitizer().Reveal(override), releasesURLEnv)
	}
	ctx, check.cancel = context.WithTimeout(ctx, github.Timeout)
	go func() {
		defer close(check.done)
		defer closeLog()
		checker := releaseservices.NewChecker(source, stampfile.New(cfg.Paths.State), current, time.Now)
		outcome, err := checker.Check(ctx)
		logReleaseCheck(ctx, logger, outcome, err)
		if err == nil && outcome.Newer {
			check.notice = releaseNotice(outcome)
		}
	}()
	return check
}

func logReleaseCheck(ctx context.Context, logger contracts.Logger, outcome releasedomain.Outcome, err error) {
	switch {
	case err != nil:
		logger.Warn(ctx, "release check failed", "asked", outcome.Asked, "error", err.Error())
	case !outcome.Asked:
		return
	case outcome.Newer:
		logger.Info(ctx, "release check found a newer release", "latest", outcome.Latest.String(), "current", outcome.Current.String())
	default:
		logger.Info(ctx, "release check found no newer release", "latest", outcome.Latest.String(), "current", outcome.Current.String())
	}
}

func (c *releaseCheck) notices() []string {
	if c.source == "" {
		return nil
	}
	return []string{c.source}
}

func (c *releaseCheck) finish(stderr io.Writer, exitCode *int) {
	if *exitCode != agentdomain.ExitSuccess {
		c.cancel()
		return
	}
	<-c.done
	c.cancel()
	if c.notice != "" {
		_, _ = fmt.Fprintf(stderr, "zest: %s\n", c.notice)
	}
}

func releaseCheckForInteractive(ctx context.Context, configFile string, stdin io.Reader, stdout io.Writer) *releaseCheck {
	if !isTerminal(stdin) || !isTerminalWriter(stdout) {
		return noReleaseCheck()
	}
	return startReleaseCheck(ctx, os.Getenv, configFile)
}

func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && isTerminal(f)
}
