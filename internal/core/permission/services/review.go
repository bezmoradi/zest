package services

import (
	"cmp"
	"context"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	detailReviewRuns  = "a review's reads and commands run without asking"
	detailReviewNever = "it needs your answer, and a review never asks"
)

func (p *Policy) review(ctx context.Context, req domain.ApprovalRequest) domain.Decision {
	if why := req.Shell.ReviewRefusal; why != "" {
		return refusedInReview(why)
	}
	if d, ok := p.automatic(ctx, &req); ok {
		return d
	}
	if why := req.Action.RefusedInReview(req.Review, req.Shell); why != "" {
		return refusedInReview(why)
	}
	return domain.Decision{Allowed: true, Source: domain.SourceReview, Detail: detailReviewRuns, HardenGit: domain.GitCommand(req.Shell.Words)}
}

func refusedInReview(why string) domain.Decision {
	return domain.Decision{Allowed: false, Source: domain.SourceReview, Detail: why}
}

func (p *Policy) reviewRefusal(effort *domain.Effort, req domain.ApprovalRequest, asWritten domain.Survey) (refused, asks string) {
	ask, script := p.asklist(), req.Action.Script()
	judged := func(read domain.Survey, filledIn bool) (string, string) {
		spot := domain.NewSpot(p.kindsFor(req), req.SessionRoot, p.cfg.Places, read, effort.Fresh())
		spot.NotesLinks()
		refused, asks := read.ReviewRefuses(ask, spot, filledIn)
		if refused == "" && effort.MissedAny() {
			return effort.UnseenAsks(p.cfg.Places.Home), ""
		}
		return refused, asks
	}
	refused, asks = judged(asWritten, !asWritten.GivesValues())
	if refused != "" || !asWritten.GivesValues() {
		return refused, asks
	}
	reading := effort.Fresh()
	script.WrittenOut = true
	for ways := 1; script.Pick < ways; script.Pick++ {
		read := surveyed(reading, p.cfg.Classifier, script, req.SessionRoot)
		if reading.Spent() {
			return domain.ReviewUnread, ""
		}
		refused, listed := judged(read, true)
		if refused != "" {
			return refused, ""
		}
		asks = cmp.Or(asks, listed)
		ways = max(ways, read.WaysGiven())
	}
	return "", asks
}
