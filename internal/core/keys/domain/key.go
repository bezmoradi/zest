package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

var (
	ErrKeyMissing = errors.New("no API key found")
	ErrKeyInvalid = errors.New("the API key is empty or contains spaces or control characters")
	ErrKeyRefused = errors.New("the API key's store was refused")
)

const MaxStoredBytes = 2900

const hidden = "[Zest's API key, hidden]"

type Key struct {
	secret *string
}

func NewKey(value string) (Key, error) {
	if value == "" || strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return Key{}, ErrKeyInvalid
	}
	return Key{secret: &value}, nil
}

func CheckLength(value string) error {
	if len(value) > MaxStoredBytes {
		return fmt.Errorf("the API key is longer than %d bytes, the most Zest stores", MaxStoredBytes)
	}
	return nil
}

func (k Key) Reveal() string {
	if k.secret == nil {
		return ""
	}
	return *k.secret
}

func (k Key) String() string {
	return hidden
}

func (k Key) GoString() string {
	return hidden
}

type StorableKey struct {
	key Key
}

func NewStorableKey(key Key) (StorableKey, error) {
	value := key.Reveal()
	if value == "" {
		return StorableKey{}, ErrKeyInvalid
	}
	if err := CheckLength(value); err != nil {
		return StorableKey{}, err
	}
	return StorableKey{key: key}, nil
}

func (k StorableKey) Reveal() (string, error) {
	value := k.key.Reveal()
	if value == "" {
		return "", ErrKeyInvalid
	}
	return value, nil
}

func (k StorableKey) String() string {
	return k.key.String()
}

func (k StorableKey) GoString() string {
	return k.key.GoString()
}

type reasonError struct {
	reason string
	kind   error
}

func (e reasonError) Error() string { return e.reason }

func (e reasonError) Unwrap() error { return e.kind }

type hintedError struct {
	error
	hint string
}

func (e hintedError) Unwrap() error { return e.error }

func (e hintedError) OwnWords() []string { return []string{e.hint} }

func Hinted(hint string, err error) error {
	return hintedError{err, hint}
}

func Missing(reason string) error {
	return reasonError{reason: reason, kind: ErrKeyMissing}
}

func Refused(reason string) error {
	return reasonError{reason: reason, kind: ErrKeyRefused}
}

const (
	serverAccountPrefix = "server-"
	keyFileSuffix       = "-api-key"
	originDigits        = 12
)

func ServerAccount(server, origin string) string {
	sum := sha256.Sum256([]byte(origin))
	return serverAccountPrefix + server + "-" + hex.EncodeToString(sum[:])[:originDigits]
}

func ServerKeyFile(account string) string {
	return account + keyFileSuffix
}

func ServerOfKeyFile(name string) (server string, ok bool) {
	account, isKey := strings.CutSuffix(name, keyFileSuffix)
	rest, isServers := strings.CutPrefix(account, serverAccountPrefix)
	at := len(rest) - originDigits - 1
	if !isKey || !isServers || at < 1 || rest[at] != '-' || strings.Trim(rest[at+1:], "0123456789abcdef") != "" {
		return "", false
	}
	return rest[:at], true
}
