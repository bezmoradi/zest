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
	result chan releaseResult
	source string
}

type releaseResult struct {
	outcome releasedomain.Outcome
	err     error
}

type releaseNotices struct {
	start  []string
	result <-chan releaseResult
	stop   context.CancelFunc
}

func releaseNotice(outcome releasedomain.Outcome) []agentdomain.NoticePart {
	latest := outcome.Latest.String()
	return []agentdomain.NoticePart{
		{Text: fmt.Sprintf("Zest %s is available (you have %s): type ", latest, outcome.Current.String())},
		{Text: "/update", Command: true},
		{Text: " to install it, or run zest update. Release notes: " + releasesPageURL + latest},
	}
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
	check := &releaseCheck{cancel: func() {}, done: make(chan struct{}), result: make(chan releaseResult)}
	close(check.done)
	close(check.result)
	return check
}

func failedReleaseCheck(err error) *releaseCheck {
	check := &releaseCheck{cancel: func() {}, done: make(chan struct{}), result: make(chan releaseResult, 1)}
	check.result <- releaseResult{err: err}
	close(check.done)
	close(check.result)
	return check
}

func startReleaseCheck(ctx context.Context, getenv func(string) string, configFile string) *releaseCheck {
	current, ok := releasedomain.ParseVersion(zestVersion)
	cfg, err := loadConfig(configFile)
	if !ok || err != nil || !cfg.UpdatesCheck || inCI(getenv) {
		return noReleaseCheck()
	}
	rawURL, override := releaseSourceURL(getenv)
	source, err := github.New(rawURL)
	if err != nil {
		return failedReleaseCheck(err)
	}
	check := &releaseCheck{done: make(chan struct{}), result: make(chan releaseResult, 1)}
	if override != "" {
		check.source = releaseSourceNotice(override)
	}
	ctx, check.cancel = context.WithTimeout(ctx, github.Timeout)
	go func() {
		defer restoreTerminalOnPanic()
		defer close(check.done)
		defer close(check.result)
		outcome, err := releaseservices.NewChecker(source, current).Check(ctx)
		check.result <- releaseResult{outcome: outcome, err: err}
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
	n := releaseNotices{result: c.result, stop: c.cancel}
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
	once    sync.Once
	running chan struct{}
	result  <-chan releaseResult
	stop    context.CancelFunc
	sink    agentports.EventSink
	logger  contracts.Logger
}

func (n releaseNotices) showIn(sessions tui.Sessions, sink agentports.EventSink, logger contracts.Logger) *releaseNoticeSessions {
	return &releaseNoticeSessions{Sessions: sessions, result: n.result, stop: n.stop, sink: sink, logger: logger}
}

func (s *releaseNoticeSessions) finish() {
	s.stop()
	s.once.Do(func() {})
	if s.running != nil {
		<-s.running
	}
}

func (s *releaseNoticeSessions) Open(ctx context.Context) (tui.Session, error) {
	s.once.Do(func() {
		s.running = make(chan struct{})
		go func() {
			defer restoreTerminalOnPanic()
			defer close(s.running)
			r, ok := <-s.result
			if !ok {
				return
			}
			logReleaseCheck(ctx, s.logger, r.outcome, r.err)
			if r.err != nil || !r.outcome.Newer {
				return
			}
			notice := releaseNotice(r.outcome)
			if err := s.sink.Emit(agentdomain.Event{Kind: agentdomain.EventNotice, Text: agentdomain.NoticeText(notice), Notice: notice}); err != nil {
				s.logger.Warn(ctx, "newer-release notice not shown", "error", err.Error())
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
