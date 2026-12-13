package openai

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const maxModelListBytes = 8 << 20

func (a *Adapter) ChecksKey(ctx context.Context) error {
	key, err := a.keys.Load(ctx)
	if err != nil {
		return fmt.Errorf("loading the API key from %s: %w", a.keys.Source(), err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.models, nil)
	if err != nil {
		return fmt.Errorf("creating the model list request: %w", err)
	}
	req.Header.Set("authorization", "Bearer "+key.Reveal())
	res, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("the model list request failed: %w", err)
	}
	_, readErr := io.Copy(io.Discard, io.LimitReader(res.Body, maxModelListBytes))
	closeErr := res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("%w (status %d)", domain.ErrKeyRejected, res.StatusCode)
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("the model list request failed with status %d", res.StatusCode)
	case readErr != nil:
		return fmt.Errorf("reading the model list: %w", readErr)
	case closeErr != nil:
		return fmt.Errorf("closing the model list answer: %w", closeErr)
	}
	return nil
}
