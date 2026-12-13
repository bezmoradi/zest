package anthropic

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const hashPrefix = "sha256:"

func (a *Adapter) trace(scope domain.TraceScope, kind string, fields ...any) {
	if a.tracer == nil {
		return
	}
	a.tracer.Trace(kind, append(scope.Fields(), fields...)...)
}

func (a *Adapter) traceRequest(scope domain.TraceScope, attempt int, body []byte) {
	if a.tracer == nil {
		return
	}
	traced, messages, err := hashMessages(body)
	if err != nil {
		a.trace(scope, "trace_error", "error", "the request body couldn't be split into messages: "+err.Error())
		return
	}
	for _, m := range messages {
		a.trace(scope, "message", "hash", m.hash, "message", m.raw)
	}
	a.trace(scope, "request", "attempt", attempt, "body", traced)
}

type tracedMessage struct {
	hash string
	raw  jsontext.Value
}

func hashMessages(body []byte) (jsontext.Value, []tracedMessage, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(body))
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out)
	var messages []tracedMessage
	if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '{' {
		return nil, nil, errors.Join(errors.New("the body isn't a JSON object"), err)
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return nil, nil, err
	}
	for dec.PeekKind() != '}' {
		key, err := dec.ReadToken()
		if err != nil {
			return nil, nil, err
		}
		if err := enc.WriteToken(key); err != nil {
			return nil, nil, err
		}
		if key.String() != "messages" {
			value, err := dec.ReadValue()
			if err != nil {
				return nil, nil, err
			}
			if err := enc.WriteValue(value); err != nil {
				return nil, nil, err
			}
			continue
		}
		if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '[' {
			return nil, nil, errors.Join(errors.New("messages isn't a list"), err)
		}
		if err := enc.WriteToken(jsontext.BeginArray); err != nil {
			return nil, nil, err
		}
		for dec.PeekKind() != ']' {
			value, err := dec.ReadValue()
			if err != nil {
				return nil, nil, err
			}
			sum := sha256.Sum256(value)
			hash := hashPrefix + hex.EncodeToString(sum[:])
			messages = append(messages, tracedMessage{hash: hash, raw: value.Clone()})
			if err := enc.WriteToken(jsontext.String(hash)); err != nil {
				return nil, nil, err
			}
		}
		if _, err := dec.ReadToken(); err != nil {
			return nil, nil, err
		}
		if err := enc.WriteToken(jsontext.EndArray); err != nil {
			return nil, nil, err
		}
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, nil, err
	}
	if err := enc.WriteToken(jsontext.EndObject); err != nil {
		return nil, nil, err
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, nil, fmt.Errorf("data after the body's end: %w", err)
	}
	return jsontext.Value(bytes.TrimSpace(out.Bytes())), messages, nil
}
