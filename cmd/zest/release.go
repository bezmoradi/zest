package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/releases/github"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	releasedomain "github.com/bezmoradi/zest/internal/core/releases/domain"
	releaseservices "github.com/bezmoradi/zest/internal/core/releases/services"
)

const (
	releasesURLEnv  = "ZEST_RELEASES_URL"
	releasesPageURL = "https://github.com/bezmoradi/zest/releases/tag/"
)

var ciEnv = []string{"CI", "GITHUB_ACTIONS"}

type releaseCheck struct {
	cancel context.CancelFunc
	done   chan struct{}
	newer  chan string
	source string
}

type releaseNotices struct {
	start []string
	newer <-chan string
}

func releaseNotice(outcome releasedomain.Outcome) string {
	latest := outcome.Latest.String()
	return fmt.Sprintf("Zest %s is available (you have %s): type /update to install it, or run zest update. Release notes: %s%s", latest, outcome.Current.String(), releasesPageURL, latest)
}

func inCI(getenv func(string) string) bool {
	for _, name := range ciEnv {
		if getenv(name) != "" {
			return true
		}
	}
	return false
}

func releaseSourceURL(getenv func(string) string) (rawURL, override string) {
	override = getenv(releasesURLEnv)
	if override != "" {
		return override, override
	}
	return github.LatestURL, ""
}

func releaseSourceNotice(override string) string {
	return fmt.Sprintf("using the release source %s (from %s)", newSanitizer().Reveal(override), releasesURLEnv)
}

func noReleaseCheck() *releaseCheck {
	check := &releaseCheck{cancel: func() {}, done: make(chan struct{}), newer: make(chan string)}
	close(check.done)
	close(check.newer)
	return check
}

func startReleaseCheck(ctx context.Context, getenv func(string) string, configFile string) *releaseCheck {
	current, ok := releasedomain.ParseVersion(VERSION)
	cfg, err := loadConfig(configFile)
	if !ok || err != nil || !cfg.UpdatesCheck || inCI(getenv) {
		return noReleaseCheck()
	}
	rawURL, override := releaseSourceURL(getenv)
	logger, closeLog := newLogger(cfg.Paths, io.Discard)
	source, err := github.New(rawURL)
	if err != nil {
		logger.Warn(ctx, "release check failed", "error", err.Error())
		closeLog()
		return noReleaseCheck()
	}
	check := &releaseCheck{done: make(chan struct{}), newer: make(chan string, 1)}
	if override != "" {
		check.source = releaseSourceNotice(override)
	}
	ctx, check.cancel = context.WithTimeout(ctx, github.Timeout)
	go func() {
		defer close(check.done)
		defer close(check.newer)
		defer closeLog()
		outcome, err := releaseservices.NewChecker(source, current).Check(ctx)
		logReleaseCheck(ctx, logger, outcome, err)
		if err == nil && outcome.Newer {
			check.newer <- releaseNotice(outcome)
		}
	}()
	return check
}

func logReleaseCheck(ctx context.Context, logger contracts.Logger, outcome releasedomain.Outcome, err error) {
	switch {
	case err != nil:
		logger.Warn(ctx, "release check failed", "error", err.Error())
	case outcome.Newer:
		logger.Info(ctx, "release check found a newer release", "latest", outcome.Latest.String(), "current", outcome.Current.String())
	default:
		logger.Info(ctx, "release check found no newer release", "latest", outcome.Latest.String(), "current", outcome.Current.String())
	}
}

func (c *releaseCheck) notices() releaseNotices {
	n := releaseNotices{newer: c.newer}
	if c.source != "" {
		n.start = []string{c.source}
	}
	return n
}

func (c *releaseCheck) finish() {
	c.cancel()
	<-c.done
}

type releaseNoticeSessions struct {
	tui.Sessions
	once   sync.Once
	newer  <-chan string
	sink   agentports.EventSink
	logger contracts.Logger
}

func (n releaseNotices) showIn(sessions tui.Sessions, sink agentports.EventSink, logger contracts.Logger) tui.Sessions {
	return &releaseNoticeSessions{Sessions: sessions, newer: n.newer, sink: sink, logger: logger}
}

func (s *releaseNoticeSessions) Open(ctx context.Context) (tui.Session, error) {
	s.once.Do(func() {
		go func() {
			if text, ok := <-s.newer; ok {
				if err := s.sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: text}); err != nil {
					s.logger.Warn(ctx, "newer-release notice not shown", "error", err.Error())
				}
			}
		}()
	})
	return s.Sessions.Open(ctx)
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
