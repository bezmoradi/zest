package main

import (
	"context"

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

func withReview(ws agentports.Workspace, cfg configs.Config, root string, sh shell, sanitizer contracts.Sanitizer, saved *savedOutputFolder) (agentports.Workspace, error) {
	inner := tools.NewRegistry()
	bashCfg := bashConfig(cfg, root, sh, sanitizer)
	bashCfg.Background = nil
	bashCfg.ReadTool, bashCfg.SearchTool = true, true
	if err := inner.Register(bash.New(bashCfg)); err != nil {
		return ws, err
	}
	readTool, err := newReadTool(cfg, root, sanitizer, saved, readScope{insideOnly: isolatedOnly(sh, readIsolated), searchTool: true})
	if err != nil {
		return ws, err
	}
	if err := inner.Register(readTool); err != nil {
		return ws, err
	}
	searchTool, err := newSearchTool(cfg, root, sanitizer, saved, readScope{insideOnly: isolatedOnly(sh, searchIsolated)})
	if err != nil {
		return ws, err
	}
	if err := inner.Register(searchTool); err != nil {
		return ws, err
	}
	ws.ReviewTools = inner
	return ws, nil
}

func reviewPrompts() ([]agentdomain.ReviewerPrompt, error) {
	prompts := reviewers.Prompts()
	out := make([]agentdomain.ReviewerPrompt, len(prompts))
	for i, p := range prompts {
		out[i] = agentdomain.ReviewerPrompt{Name: p.Name, Prompt: p.Text}
	}
	return out, agentdomain.CheckReviewerPrompts(out)
}

var typedText = instructions.TypedText

func newReviewChanges(cfg configs.Config) gitrepo.Finder {
	own := ownFolders(zestFolders(cfg.Paths))
	return gitrepo.Finder{Env: commandEnv(cfg), Own: own.holds}
}

type loggedReviewer struct {
	reviewer agentports.Reviewer
	logger   contracts.Logger
	session  string
}

func (r loggedReviewer) Review(ctx context.Context, req agentdomain.ReviewRequest) agentdomain.ReviewEnd {
	r.logger.Info(ctx, "review started", "session", r.session)
	end := r.reviewer.Review(ctx, req)
	if end.Refused != "" {
		r.logger.Info(ctx, "review refused", "session", r.session)
		return end
	}
	logRunEnd(ctx, r.logger, "review ended", r.session, end.RunEnd)
	return end
}

func (r loggedReviewer) StopReviewRow(id int) bool {
	return r.reviewer.StopReviewRow(id)
}
