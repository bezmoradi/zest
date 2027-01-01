package wire

import (
	"fmt"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type Tuning struct {
	CompactAt      int
	AutoCompactOff bool
	MaxRetries     int
	MaxRetryWait   time.Duration
	SilenceTimeout time.Duration
	Windows        map[string]int64
	FormatOf       func(model string) string
}

func (t Tuning) MarkBroken(pe *conversation.ProviderError) {
	pe.StreamStarted = true
	pe.NoResend = pe.NoResend || t.MaxRetries == 0
}

func (t Tuning) Validate(minCompactAt int) error {
	if t.CompactAt < minCompactAt {
		return fmt.Errorf("the compaction trigger must be at least %d, got %d", minCompactAt, t.CompactAt)
	}
	if t.MaxRetries < 0 || t.MaxRetries > MaxRetries {
		return fmt.Errorf("the retry count must be from 0 to %d, got %d", MaxRetries, t.MaxRetries)
	}
	if t.MaxRetryWait < 0 || t.MaxRetryWait > maxRetryWaitLimit {
		return fmt.Errorf("the longest wait before a retry must be from 0 to %s, got %s", maxRetryWaitLimit, t.MaxRetryWait)
	}
	if t.SilenceTimeout < MinSilenceTimeout || t.SilenceTimeout > MaxSilenceTimeout {
		return fmt.Errorf("the silence timeout must be from %s to %s, got %s", MinSilenceTimeout, MaxSilenceTimeout, t.SilenceTimeout)
	}
	return nil
}
