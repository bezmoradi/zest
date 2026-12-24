package wire

import "fmt"

type Tuning struct {
	CompactAt      int
	AutoCompactOff bool
	MaxRetries     int
}

func (t Tuning) Validate(minCompactAt int) error {
	if t.CompactAt < minCompactAt {
		return fmt.Errorf("the compaction trigger must be at least %d, got %d", minCompactAt, t.CompactAt)
	}
	if t.MaxRetries < 0 || t.MaxRetries > MaxRetries {
		return fmt.Errorf("the retry count must be from 0 to %d, got %d", MaxRetries, t.MaxRetries)
	}
	return nil
}
