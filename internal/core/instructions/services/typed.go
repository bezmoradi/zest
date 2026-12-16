package services

import "github.com/bezmoradi/zest/internal/core/instructions/domain"

func TypedText(message string) string {
	return domain.StripBlocks(message)
}
