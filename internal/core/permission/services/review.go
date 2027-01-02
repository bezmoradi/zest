package services

import (
	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	detailReviewRuns  = "a review's reads and commands run without asking"
	detailReviewNever = "it needs your answer, and a review never asks"
)

func (p *Policy) review(req domain.ApprovalRequest) domain.Decision {
	if why := req.Action.RefusedInReview(req.Review, req.Shell, p.asklist()); why != "" {
		return refusedInReview(why)
	}
	return domain.Decision{Allowed: true, Source: domain.SourceReview, Detail: detailReviewRuns, HardenGit: domain.GitCommand(req.Shell.Words)}
}

func refusedInReview(why string) domain.Decision {
	return domain.Decision{Allowed: false, Source: domain.SourceReview, Detail: why}
}
