package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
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
	mu     sync.Mutex
	notice string
	taken  bool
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

func startReleaseCheck(ctx context.Context, getenv func(string) string, configFile string, enabled bool) *releaseCheck {
	check := &releaseCheck{done: make(chan struct{})}
	current, ok := releasedomain.ParseVersion(VERSION)
	cfg, err := loadConfig(configFile)
	settings := releasedomain.Settings{Enabled: enabled && err == nil && cfg.UpdatesCheck && releaseCheckEnabled(getenv), Interactive: true}
	if !ok || err != nil || !settings.Allowed() {
		check.cancel = func() {}
		close(check.done)
		return check
	}
	rawURL := github.LatestURL
	if override := getenv(releasesURLEnv); override != "" {
		rawURL = override
	}
	logger, closeLog := newLogger(cfg.Paths, io.Discard)
	ctx, check.cancel = context.WithTimeout(ctx, github.Timeout)
	go func() {
		defer close(check.done)
		defer closeLog()
		source, err := github.New(rawURL)
		if err != nil {
			logger.Warn(ctx, "release check failed", "error", err.Error())
			return
		}
		checker := releaseservices.NewChecker(source, stampfile.New(cfg.Paths.State), current, settings, time.Now)
		outcome, err := checker.Check(ctx)
		logReleaseCheck(ctx, logger, outcome, err)
		if err == nil && outcome.Newer {
			check.mu.Lock()
			check.notice = releaseNotice(outcome)
			check.mu.Unlock()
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

func (c *releaseCheck) Done() <-chan struct{} {
	return c.done
}

func (c *releaseCheck) TakeNotice() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.taken || c.notice == "" {
		return "", false
	}
	c.taken = true
	return c.notice, true
}

func (c *releaseCheck) finish(stderr io.Writer, exitCode *int) {
	if *exitCode != agentdomain.ExitSuccess {
		c.cancel()
		return
	}
	<-c.done
	c.cancel()
	if text, ok := c.TakeNotice(); ok {
		_, _ = fmt.Fprintf(stderr, "zest: %s\n", text)
	}
}

func releaseCheckForInteractive(ctx context.Context, configFile string, stdin io.Reader, stdout, stderr io.Writer, exitCode *int) func() {
	if !isTerminal(stdin) || !isTerminalWriter(stdout) {
		return func() {}
	}
	check := startReleaseCheck(ctx, os.Getenv, configFile, true)
	return func() { check.finish(stderr, exitCode) }
}

func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && isTerminal(f)
}
