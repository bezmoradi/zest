package main

import (
	"context"
	"fmt"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/changes/gitrepo"
	"github.com/bezmoradi/zest/internal/adapters/instructions/reviewers"
	"github.com/bezmoradi/zest/internal/adapters/tools"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

func withReview(ctx context.Context, ws agentports.Workspace, cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer, saved *savedOutputFolder) (agentports.Workspace, error) {
	inner := tools.NewRegistry()
	bashCfg := bashConfig(cfg, root, sh, sanitizer)
	bashCfg.Background = nil
	if err := inner.Register(bash.New(bashCfg)); err != nil {
		return ws, err
	}
	readers, err := newReaders(ctx, cfg, root, sh, sanitizer, saved, noOldChat)
	if err != nil {
		return ws, err
	}
	for _, tool := range readers {
		if err := inner.Register(tool); err != nil {
			return ws, err
		}
	}
	ws.ReviewTools = inner
	return ws, nil
}

var reviewPrompts = agentdomain.ReviewPrompts{Reviewer: reviewers.Adversarial, Adjudicator: reviewers.Adjudicator}

var typedText = instructions.TypedText

func newReviewChanges(config func() configs.Config) gitrepo.Finder {
	paths := config().Paths
	own := ownFolders(zestFolders(paths))
	return gitrepo.Finder{Env: childEnv(config), Home: paths.UserHome, Own: own.holds, Git: reviewGit}
}

func newCommits(config func() configs.Config) gitrepo.Commits {
	return gitrepo.Commits{Env: childEnv(config), Git: gitConfigGit}
}

func reviewGit(ctx context.Context, root string) (string, error) {
	path, trap, err := trustedGit(ctx, root)
	if trap != "" {
		return "", agentdomain.RefuseReview("`/review` won't run a git the project can supply. Change PATH so it finds your own git first, then run `/review` again. %s.", trap)
	}
	if err != nil {
		return "", fmt.Errorf("find git: %w", err)
	}
	return path, nil
}

type loggedReviewer struct {
	reviewer reviewerAndAgents
	logger   contracts.Logger
	session  string
	checks   runChecks
}

type reviewerAndAgents interface {
	agentports.Reviewer
	agentports.AgentRunner
}

func (r loggedReviewer) Review(ctx context.Context, req agentdomain.ReviewRequest) agentdomain.PanelEnd {
	return r.logged(ctx, "review", func() agentdomain.PanelEnd { return r.reviewer.Review(ctx, req) })
}

func (r loggedReviewer) RunAgent(ctx context.Context, req agentdomain.AgentRequest) agentdomain.PanelEnd {
	return r.logged(ctx, "agent", func() agentdomain.PanelEnd { return r.reviewer.RunAgent(ctx, req) })
}

func (r loggedReviewer) logged(ctx context.Context, what string, work func() agentdomain.PanelEnd) agentdomain.PanelEnd {
	r.logger.Info(ctx, what+" started", "session", r.session)
	end := work()
	if end.Refused != "" {
		r.logger.Info(ctx, what+" refused", "session", r.session)
		return end
	}
	logRunEnd(ctx, r.logger, what+" ended", r.session, end.RunEnd)
	r.checks.after(ctx, end.Reason == agentdomain.EndFinished)
	return end
}

func (r loggedReviewer) StopReviewRow(id int) bool {
	return r.reviewer.StopReviewRow(id)
}
