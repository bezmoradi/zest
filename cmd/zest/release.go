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

var releaseCheckOffEnv = []string{"CI", "GITHUB_ACTIONS"}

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
	check := &releaseCheck{cancel: func() {}, done: make(chan struct{}), newer: make(chan string)}
	close(check.done)
	close(check.newer)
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
	check := &releaseCheck{done: make(chan struct{}), newer: make(chan string, 1)}
	if override != "" {
		check.source = fmt.Sprintf("using the release source %s (from %s)", newSanitizer().Reveal(override), releasesURLEnv)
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

func (c *releaseCheck) finish(io.Writer, *int) {
	c.cancel()
	<-c.done
}

type releaseNoticeSessions struct {
	tui.Sessions
	once  sync.Once
	newer <-chan string
	sink  agentports.EventSink
}

func (n releaseNotices) showIn(sessions tui.Sessions, sink agentports.EventSink) tui.Sessions {
	return &releaseNoticeSessions{Sessions: sessions, newer: n.newer, sink: sink}
}

func (s *releaseNoticeSessions) Open(ctx context.Context) (tui.Session, error) {
	s.once.Do(func() {
		go func() {
			if text, ok := <-s.newer; ok {
				_ = s.sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: text})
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
