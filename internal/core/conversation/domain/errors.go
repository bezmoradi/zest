package domain

import (
	"errors"
	"fmt"
	"strings"
)

var (
	ErrUnsupported = errors.New("not supported by this provider")
	ErrKeyRejected = errors.New("the API rejected the key")
)

type ErrorKind int

const (
	ErrorAuthentication ErrorKind = iota + 1
	ErrorPermission
	ErrorBilling
	ErrorInvalidRequest
	ErrorNotFound
	ErrorTooLarge
	ErrorContextOverflow
	ErrorRateLimit
	ErrorSpendLimit
	ErrorOverloaded
	ErrorServer
	ErrorTransport
	ErrorTimeout
	ErrorMalformedStream
	ErrorCancelled
	ErrorThinkingRefused
	ErrorToolChangeRefused
	ErrorModelUnavailable
	ErrorConflict
)

var errorKindNames = map[ErrorKind]string{
	ErrorAuthentication:    "authentication",
	ErrorPermission:        "permission",
	ErrorBilling:           "billing",
	ErrorInvalidRequest:    "invalid request",
	ErrorNotFound:          "not found",
	ErrorTooLarge:          "request too large",
	ErrorContextOverflow:   "prompt too long",
	ErrorRateLimit:         "rate limit",
	ErrorSpendLimit:        "spend limit",
	ErrorOverloaded:        "overloaded",
	ErrorServer:            "server error",
	ErrorTransport:         "connection error",
	ErrorTimeout:           "request time limit",
	ErrorMalformedStream:   "malformed response",
	ErrorCancelled:         "cancelled",
	ErrorThinkingRefused:   "earlier thinking refused",
	ErrorToolChangeRefused: "change of tools refused",
	ErrorModelUnavailable:  "model not available",
	ErrorConflict:          "conflict",
}

func (k ErrorKind) String() string {
	if name, ok := errorKindNames[k]; ok {
		return name
	}
	return fmt.Sprintf("error kind %d", int(k))
}

type ToolSwitch int

const (
	ToolsUnswitched ToolSwitch = iota
	ToolsSwitched
	ToolsSwitchCompacted
)

type ProviderError struct {
	Kind           ErrorKind
	Status         int
	RequestID      string
	Message        string
	StreamStarted  bool
	Usage          Usage
	CustomEndpoint bool
	ToolSwitch     ToolSwitch
}

func (e *ProviderError) About(subject string, status int) bool {
	return e.Status == status && strings.Contains(strings.ToLower(e.Message), subject)
}

func (e *ProviderError) Error() string {
	msg := e.Kind.String()
	if e.Status != 0 {
		msg = fmt.Sprintf("%s (HTTP %d)", msg, e.Status)
	}
	if e.Message != "" {
		msg += ": " + e.Message
	}
	if e.RequestID != "" {
		msg += " [request-id " + e.RequestID + "]"
	}
	return msg
}

func (e *ProviderError) DoesNotFit() bool {
	return e.Kind == ErrorContextOverflow || e.Kind == ErrorTooLarge
}

func (e *ProviderError) ResendableAfterStreamStart() bool {
	return e.StreamStarted && e.Unavailable()
}

func (e *ProviderError) Unavailable() bool {
	switch e.Kind {
	case ErrorOverloaded, ErrorServer, ErrorRateLimit, ErrorTransport, ErrorConflict:
		return true
	}
	return false
}
