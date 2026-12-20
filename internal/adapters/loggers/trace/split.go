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

var (
	hashedParts = map[string]bool{"system": true, "instructions": true, "tools": true}
	hashedLists = map[string]bool{"messages": true, "input": true}
)

type splitMessage struct {
	hash string
	raw  jsontext.Value
}

func hashed(value jsontext.Value) splitMessage {
	sum := sha256.Sum256(value)
	return splitMessage{hash: hashPrefix + hex.EncodeToString(sum[:]), raw: value.Clone()}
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
		name := key.String()
		if err := enc.WriteToken(key); err != nil {
			return nil, nil, err
		}
		if !hashedLists[name] {
			value, err := dec.ReadValue()
			if err != nil {
				return nil, nil, err
			}
			if !hashedParts[name] {
				if err := enc.WriteValue(value); err != nil {
					return nil, nil, err
				}
				continue
			}
			part := hashed(value)
			messages = append(messages, part)
			if err := enc.WriteToken(jsontext.String(part.hash)); err != nil {
				return nil, nil, err
			}
			continue
		}
		if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '[' {
			return nil, nil, errors.Join(fmt.Errorf("%s isn't a list", name), err)
		}
		if err := enc.WriteToken(jsontext.BeginArray); err != nil {
			return nil, nil, err
		}
		for dec.PeekKind() != ']' {
			value, err := dec.ReadValue()
			if err != nil {
				return nil, nil, err
			}
			m := hashed(value)
			messages = append(messages, m)
			if err := enc.WriteToken(jsontext.String(m.hash)); err != nil {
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
