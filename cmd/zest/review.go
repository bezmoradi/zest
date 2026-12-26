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
	readTool, err := newReadTool(ctx, cfg, root, sanitizer, saved, readScope{insideOnly: isolatedOnly(sh, readIsolated)})
	if err != nil {
		return ws, err
	}
	if err := inner.Register(readTool); err != nil {
		return ws, err
	}
	searchTool, err := newSearchTool(ctx, cfg, root, sanitizer, saved, readScope{insideOnly: isolatedOnly(sh, searchIsolated)})
	if err != nil {
		return ws, err
	}
	if err := inner.Register(searchTool); err != nil {
		return ws, err
	}
	ws.ReviewTools = inner
	return ws, nil
}

var reviewPrompts = agentdomain.ReviewPrompts{Reviewer: reviewers.Adversarial, Adjudicator: reviewers.Adjudicator}

var typedText = instructions.TypedText

func newReviewChanges(cfg configs.Config) gitrepo.Finder {
	own := ownFolders(zestFolders(cfg.Paths))
	return gitrepo.Finder{Env: commandEnv(cfg), Own: own.holds, Git: reviewGit}
}

func newCommits(cfg configs.Config) gitrepo.Commits {
	return gitrepo.Commits{Env: commandEnv(cfg), Git: gitConfigGit}
}

func reviewGit(ctx context.Context, root string) (string, error) {
	path, trap, err := trustedGit(ctx, root)
	if trap != "" {
		return "", &agentdomain.ReviewRefusal{Text: "/review won't run a git the project can supply. Change PATH so it finds your own git first, then run /review again. " + trap + "."}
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
	deleted  *deletedWatch
}

type reviewerAndAgents interface {
	agentports.Reviewer
	agentports.AgentRunner
}

func (r loggedReviewer) Review(ctx context.Context, req agentdomain.ReviewRequest) agentdomain.ReviewEnd {
	return r.logged(ctx, "review", func() agentdomain.ReviewEnd { return r.reviewer.Review(ctx, req) })
}

func (r loggedReviewer) RunAgent(ctx context.Context, req agentdomain.AgentRequest) agentdomain.ReviewEnd {
	return r.logged(ctx, "agent", func() agentdomain.ReviewEnd { return r.reviewer.RunAgent(ctx, req) })
}

func (r loggedReviewer) logged(ctx context.Context, what string, work func() agentdomain.ReviewEnd) agentdomain.ReviewEnd {
	r.logger.Info(ctx, what+" started", "session", r.session)
	end := work()
	if end.Refused != "" {
		r.logger.Info(ctx, what+" refused", "session", r.session)
		return end
	}
	logRunEnd(ctx, r.logger, what+" ended", r.session, end.RunEnd)
	r.deleted.check(ctx, end.Reason == agentdomain.EndFinished)
	return end
}

func (r loggedReviewer) StopReviewRow(id int) bool {
	return r.reviewer.StopReviewRow(id)
}
