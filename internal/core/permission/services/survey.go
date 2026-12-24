package services

import (
	"context"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

func survey(ctx context.Context, classifier ports.Classifier, script domain.Script, root string) domain.Survey {
	effort := domain.NewEffort(ctx.Done())
	out := surveyed(effort, classifier, script, root)
	out.Exhausted = effort.Spent()
	return out
}

func surveyed(effort *domain.Effort, classifier ports.Classifier, script domain.Script, root string) domain.Survey {
	if script.Depth > domain.MaxShellDepth {
		return domain.Survey{TooDeep: true}
	}
	out := domain.Survey{Classification: classifier.Classify(effort, script, root)}
	for _, call := range out.Calls {
		step := domain.Step{Reached: domain.Reach(effort, call)}
		for _, inner := range step.Scripts {
			step.Inner = append(step.Inner, surveyed(effort, classifier, inner, root))
		}
		out.Steps = append(out.Steps, step)
		if effort.Spent() {
			break
		}
	}
	return out
}
