package main

import (
	"context"
	"errors"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/instructions/reviewers"
	"github.com/bezmoradi/zest/internal/adapters/shells/gitchange"
	"github.com/bezmoradi/zest/internal/adapters/tools"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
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

func reviewPrompts() []agentdomain.ReviewerPrompt {
	prompts := reviewers.Prompts()
	out := make([]agentdomain.ReviewerPrompt, len(prompts))
	for i, p := range prompts {
		out[i] = agentdomain.ReviewerPrompt{Name: p.Name, Prompt: p.Text}
	}
	return out
}

type reviewChanges struct {
	finder gitchange.Finder
}

var _ agentports.ChangeFinder = reviewChanges{}

func newReviewChanges(cfg configs.Config) reviewChanges {
	own := ownFolders(zestFolders(cfg.Paths))
	return reviewChanges{finder: gitchange.Finder{Env: commandEnv(cfg), Own: own.holds}}
}

func (r reviewChanges) Find(ctx context.Context, root string) (agentdomain.ReviewChange, error) {
	c, err := r.finder.Find(ctx, root)
	if refusal, ok := errors.AsType[*gitchange.Refusal](err); ok {
		return agentdomain.ReviewChange{}, &agentdomain.ReviewRefusal{Text: refusal.Text}
	}
	if err != nil {
		return agentdomain.ReviewChange{}, err
	}
	files := make([]agentdomain.ReviewFile, len(c.Files))
	for i, f := range c.Files {
		files[i] = agentdomain.ReviewFile{Path: f.Path, Status: f.Status}
	}
	return agentdomain.ReviewChange{
		Top: c.Top, Base: c.Base, BaseCommit: c.BaseCommit, Remote: c.Remote,
		Fetched: c.Fetched, FetchKnown: c.FetchKnown, Head: c.Head,
		NoCommits: c.NoCommits, NoShared: c.NoShared,
		Files: files, Secret: c.Secret, Own: c.Own, Diff: c.Diff, Hashes: c.Hashes,
	}, nil
}

func (r reviewChanges) Moved(ctx context.Context, c agentdomain.ReviewChange) (string, []string) {
	files := make([]gitchange.File, len(c.Files))
	for i, f := range c.Files {
		files[i] = gitchange.File{Path: f.Path, Status: f.Status}
	}
	return r.finder.Moved(ctx, gitchange.Change{Top: c.Top, Head: c.Head, Files: files, Hashes: c.Hashes})
}

func typedPrompts(state session.Resumed) []string {
	var out []string
	for i, msg := range state.History {
		if _, ok := state.FromZest[i]; ok || msg.Role != conversation.RoleUser {
			continue
		}
		text, ok := state.Typed[i]
		if !ok {
			text = instructions.TypedText(msg.Text())
		}
		images := 0
		for _, b := range msg.Blocks {
			if b.Kind == conversation.BlockImage {
				images++
			}
		}
		if line := agentdomain.ReviewPromptLine(text, images); line != "" {
			out = append(out, line)
		}
	}
	return out
}

type loggedReviewer struct {
	reviewer agentports.Reviewer
	logger   contracts.Logger
	session  string
	prompts  []string
}

func (r loggedReviewer) Review(ctx context.Context, req agentdomain.ReviewRequest) agentdomain.ReviewEnd {
	req.Prompts = append(slices.Clone(r.prompts), req.Prompts...)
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
