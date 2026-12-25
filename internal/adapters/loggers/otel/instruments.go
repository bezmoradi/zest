package otel

import (
	"fmt"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/semconv/v1.41.0/genaiconv"
)

const (
	costMetric      = "zest.model.cost"
	toolCallsMetric = "zest.tool.calls"
	microUSDPerUSD  = 1_000_000
)

var (
	tokenBuckets    = []float64{1, 4, 16, 64, 256, 1024, 4096, 16384, 65536, 262144, 1048576, 4194304, 16777216, 67108864}
	durationBuckets = []float64{0.01, 0.02, 0.04, 0.08, 0.16, 0.32, 0.64, 1.28, 2.56, 5.12, 10.24, 20.48, 40.96, 81.92}
)

type instruments struct {
	tokens     genaiconv.ClientTokenUsage
	duration   genaiconv.ClientOperationDuration
	firstChunk genaiconv.ClientOperationTimeToFirstChunk
	cost       metric.Float64Counter
	toolCalls  metric.Int64Counter
}

func newInstruments(m metric.Meter) (instruments, error) {
	var in instruments
	var err error
	if in.tokens, err = genaiconv.NewClientTokenUsage(m, metric.WithExplicitBucketBoundaries(tokenBuckets...)); err != nil {
		return in, fmt.Errorf("creating %s: %w", in.tokens.Name(), err)
	}
	if in.duration, err = genaiconv.NewClientOperationDuration(m, metric.WithExplicitBucketBoundaries(durationBuckets...)); err != nil {
		return in, fmt.Errorf("creating %s: %w", in.duration.Name(), err)
	}
	if in.firstChunk, err = genaiconv.NewClientOperationTimeToFirstChunk(m, metric.WithExplicitBucketBoundaries(durationBuckets...)); err != nil {
		return in, fmt.Errorf("creating %s: %w", in.firstChunk.Name(), err)
	}
	if in.cost, err = m.Float64Counter(costMetric, metric.WithUnit("{USD}"), metric.WithDescription("What the model requests cost, in US dollars, as the provider reports it or by its price list. Requests whose cost is unknown aren't counted.")); err != nil {
		return in, fmt.Errorf("creating %s: %w", costMetric, err)
	}
	if in.toolCalls, err = m.Int64Counter(toolCallsMetric, metric.WithUnit("{call}"), metric.WithDescription("Tool calls the model asked for, by tool, approval source and outcome.")); err != nil {
		return in, fmt.Errorf("creating %s: %w", toolCallsMetric, err)
	}
	return in, nil
}
