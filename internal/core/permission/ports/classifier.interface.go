package ports

import "github.com/bezmoradi/zest/internal/core/permission/domain"

type Classifier interface {
	Classify(effort *domain.Effort, script domain.Script, sessionRoot string) domain.Classification
}
