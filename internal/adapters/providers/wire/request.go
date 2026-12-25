package wire

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	requestTimeout  = 60 * time.Minute
	longestAskedFor = 60 * time.Second

	MaxErrorBytes     = 64 << 10
	MaxModelListBytes = 8 << 20
	MaxLineBytes      = 16 << 20

	DataPrefix = "data:"
	DoneMarker = "[DONE]"
)

var (
	errRequestTimeout = errors.New("the request ran past its time limit")

	ErrModelList = errors.New("the model list answer isn't valid")
)

type Timing struct {
	Start      time.Time
	FirstByte  time.Duration
	FirstEvent time.Duration
}

func LimitRequest(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, requestTimeout, errRequestTimeout)
}

func Interrupted(ctx, reqCtx context.Context, silence *SilenceWatch, cause error) *domain.ProviderError {
	pe := &domain.ProviderError{Kind: domain.ErrorTransport, Message: ConnectionFailure(cause)}
	switch {
	case silence.Silent():
		pe.Message = silence.Problem(cause)
	case ctx.Err() != nil:
		pe.Kind, pe.Message = domain.ErrorCancelled, "the request was cancelled"
	case errors.Is(context.Cause(reqCtx), errRequestTimeout):
		pe.Kind, pe.Message = domain.ErrorTimeout, fmt.Sprintf("the request ran for more than %s", requestTimeout)
	}
	return pe
}

func AsksTooLong(wait time.Duration) (note string, tooLong bool) {
	if wait <= longestAskedFor {
		return "", false
	}
	return "; the API asks to wait " + waitText(wait) + " before trying again", true
}

func WaitToRetry(ctx, reqCtx context.Context, wait time.Duration) *domain.ProviderError {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-reqCtx.Done():
	}
	if ctx.Err() != nil {
		return &domain.ProviderError{Kind: domain.ErrorCancelled, Message: "cancelled while waiting to retry"}
	}
	return &domain.ProviderError{Kind: domain.ErrorTimeout, Message: "the request ran past its time limit while waiting to retry"}
}

func ShouldRetry(header http.Header, usual bool) bool {
	switch header.Get("x-should-retry") {
	case "true":
		return true
	case "false":
		return false
	}
	return usual
}
