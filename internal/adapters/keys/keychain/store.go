package keychain

import (
	"context"
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"

	"github.com/bezmoradi/zest/internal/core/keys/domain"
	"github.com/bezmoradi/zest/internal/core/keys/ports"
)

const (
	service    = "zest"
	SourceName = "keychain"
	showsKey   = "`zest key status` shows whether it did"
)

type Store struct {
	account string
	envVar  string
}

var _ ports.KeyWriter = (*Store)(nil)

func New(account, envVar string) *Store {
	return &Store{account: account, envVar: envVar}
}

func (s *Store) Source() string {
	return SourceName
}

func (s *Store) Describe() string {
	return fmt.Sprintf("the system keychain (service %q, account %q)", service, s.account)
}

func (s *Store) Load(ctx context.Context) (domain.Key, error) {
	value, err := call(ctx, func() (string, error) {
		return keyring.Get(service, s.account)
	})
	if errors.Is(err, keyring.ErrNotFound) {
		return domain.Key{}, domain.Missing(fmt.Sprintf("there is no key in %s", s.Describe()))
	}
	if stopped(err) {
		return domain.Key{}, fmt.Errorf("stopped waiting for %s to give the key: %w", s.Describe(), err)
	}
	if err != nil {
		return domain.Key{}, s.unusable("reading the key from", err)
	}
	key, err := domain.NewKey(value)
	if err != nil {
		return domain.Key{}, domain.Refused(fmt.Sprintf("%s: %v", s.Describe(), err))
	}
	return key, nil
}

func (s *Store) Save(ctx context.Context, key domain.StorableKey) error {
	value, err := key.Reveal()
	if err != nil {
		return err
	}
	_, err = call(ctx, func() (string, error) {
		return "", keyring.Set(service, s.account, value)
	})
	if stopped(err) {
		return domain.Hinted(showsKey, fmt.Errorf("stopped waiting for %s to store the key, which it may still do; %s: %w", s.Describe(), showsKey, err))
	}
	if err != nil {
		return s.unusable("storing the key in", err)
	}
	return nil
}

func (s *Store) Remove(ctx context.Context) error {
	_, err := call(ctx, func() (string, error) {
		return "", keyring.Delete(service, s.account)
	})
	if errors.Is(err, keyring.ErrNotFound) {
		return domain.Missing(fmt.Sprintf("there is no key in %s", s.Describe()))
	}
	if stopped(err) {
		return domain.Hinted(showsKey, fmt.Errorf("stopped waiting for %s to remove the key, which it may still do; %s: %w", s.Describe(), showsKey, err))
	}
	if err != nil {
		return s.unusable("removing the key from", err)
	}
	return nil
}

func stopped(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func (s *Store) unusable(doing string, cause error) error {
	otherSource := "set key_source to \"file\" to use the key file"
	if s.envVar != "" {
		otherSource = "set key_source to \"env\" to use $" + s.envVar + " or to \"file\" to use the key file"
	}
	return fmt.Errorf("can't use the system keychain: %s %s failed: %w; %s, or %s", doing, s.Describe(), cause, keychainNeeds, otherSource)
}

type result struct {
	value string
	err   error
}

func call(ctx context.Context, fn func() (string, error)) (string, error) {
	if err := sessionReady(); err != nil {
		return "", err
	}
	done := make(chan result, 1)
	go func() {
		value, err := fn()
		done <- result{value: value, err: err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-done:
		return r.value, r.err
	}
}
