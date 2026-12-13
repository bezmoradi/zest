package trace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
)

const hashPrefix = "sha256:"

type splitMessage struct {
	hash string
	raw  jsontext.Value
}

func splitMessages(body []byte) (jsontext.Value, []splitMessage, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(body))
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out)
	var messages []splitMessage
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
			messages = append(messages, splitMessage{hash: hash, raw: value.Clone()})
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
