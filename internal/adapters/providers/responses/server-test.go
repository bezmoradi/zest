package responses

import (
	"context"
	"errors"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

func (a *Adapter) TestModel(ctx context.Context, model, spoken string) (domain.ServerTest, *domain.ProviderError) {
	req := domain.ServerTestRequest(model)
	facts, refusal := a.serverReady(ctx, req)
	if refusal != nil {
		return domain.ServerTest{}, refusal
	}
	if !facts.tools.Usable() {
		return domain.ServerTest{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "the server's model list says that it takes no tools"}
	}
	as := formatNamed(spoken)
	opts := bodyOptions{format: as, facts: facts, features: map[string]bool{as.effortField(): true}}
	if facts.namesEfforts && len(facts.efforts) > 0 {
		opts.effort = facts.efforts[0]
	}
	usage, refusal := a.sendTest(ctx, req, opts)
	a.readLoaded(ctx)
	facts, _ = a.serverFacts(model)
	return domain.ServerTest{Window: facts.window, Usage: usage}, refusal
}

func (a *Adapter) sendTest(ctx context.Context, req domain.Request, opts bodyOptions) (domain.Usage, *domain.ProviderError) {
	unbuilt := func(err error) (domain.Usage, *domain.ProviderError) {
		return domain.Usage{}, &domain.ProviderError{Kind: domain.ErrorInvalidRequest, Message: "building the test message: " + err.Error()}
	}
	body, err := a.service.buildBody(req, opts)
	if err != nil {
		return unbuilt(err)
	}
	prompt, err := a.service.estimatePrompt(req, opts, body)
	if err != nil {
		return unbuilt(err)
	}
	answer, err := a.send(ctx, req, opts.format, body, prompt, nil)
	refusal, _ := errors.AsType[*domain.ProviderError](err)
	return answer.resp.Usage, onOneLine(refusal)
}
