package ports

import "github.com/bezmoradi/zest/internal/core/session/domain"

type DraftStore interface {
	SetDrafts(sessionID string, drafts []domain.Draft) (bool, error)
}
