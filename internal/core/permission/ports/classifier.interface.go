package ports

import "github.com/bezmoradi/zest/internal/core/permission/domain"

type Classifier interface {
	Classify(command, sessionRoot string) domain.Classification
}
