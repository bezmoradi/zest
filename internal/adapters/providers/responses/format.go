package responses

import "github.com/bezmoradi/zest/internal/core/conversation/domain"

type format interface {
	path() string
	effortField() string
	optionalFields() []string
	body(s *Service, req domain.Request, opts bodyOptions) ([]byte, error)
	added(s *Service, model string, messages []domain.Message, opts bodyOptions) (any, error)
	reader(r *reading) answerReader
}

type answerReader interface {
	add(data []byte, onText domain.OnText) *domain.ProviderError
	complete() bool
	answered() bool
	awaited() string
	response(requestID string, onText domain.OnText) (domain.Response, error)
}

func formatNamed(name string) format {
	if name == domain.FormatChat {
		return chatFormat{}
	}
	return responsesFormat{}
}

func (a *Adapter) formatOf(model string) format {
	return formatNamed(a.tuning.Load().FormatOf(model))
}

type responsesFormat struct{}

func (responsesFormat) path() string { return responsesPath }

func (responsesFormat) effortField() string { return featureReasoning }

func (responsesFormat) optionalFields() []string {
	return []string{featureCacheKey, featureCacheMark, featureInclude, featureReasoning}
}

func (responsesFormat) reader(r *reading) answerReader {
	return &responsesAnswer{reading: r}
}
