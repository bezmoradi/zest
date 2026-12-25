package trace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
)

const (
	hashPrefix = "sha256:"
	cacheMark  = "cache_control"

	messageBlockDepth = 3
)

var (
	hashedParts = map[string]bool{"system": true, "system_instruction": true, "instructions": true, "tools": true}
	hashedLists = map[string]bool{"messages": true, "input": true}
)

type splitMessage struct {
	hash string
	raw  jsontext.Value
}

type markedMessage struct {
	Hash string         `json:"hash"`
	Mark jsontext.Value `json:"cache_control"`
}

func hashed(value jsontext.Value) splitMessage {
	sum := sha256.Sum256(value)
	return splitMessage{hash: hashPrefix + hex.EncodeToString(sum[:]), raw: value.Clone()}
}

func liftMark(message jsontext.Value) (jsontext.Value, jsontext.Value, error) {
	if !bytes.Contains(message, []byte(`"`+cacheMark+`"`)) {
		return message, nil, nil
	}
	dec := jsontext.NewDecoder(bytes.NewReader(message))
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out, jsontext.PreserveRawStrings(true))
	var mark jsontext.Value
	for {
		tok, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		kind, length := dec.StackIndex(dec.StackDepth())
		inBlock := dec.StackDepth() == messageBlockDepth && kind == '{' && length > 0
		if inBlock && tok.String() == cacheMark {
			value, err := dec.ReadValue()
			if err != nil {
				return nil, nil, err
			}
			mark = value.Clone()
			continue
		}
		if err := enc.WriteToken(tok); err != nil {
			return nil, nil, err
		}
		if !inBlock {
			continue
		}
		value, err := dec.ReadValue()
		if err != nil {
			return nil, nil, err
		}
		if err := enc.WriteValue(value); err != nil {
			return nil, nil, err
		}
	}
	if mark == nil {
		return message, nil, nil
	}
	return jsontext.Value(bytes.TrimSpace(out.Bytes())), mark, nil
}

func messageEntry(hash string, mark jsontext.Value) (jsontext.Value, error) {
	if mark == nil {
		return json.Marshal(hash)
	}
	return json.Marshal(markedMessage{Hash: hash, Mark: mark})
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
			plain, mark, err := liftMark(value)
			if err != nil {
				return nil, nil, err
			}
			m := hashed(plain)
			messages = append(messages, m)
			entry, err := messageEntry(m.hash, mark)
			if err != nil {
				return nil, nil, err
			}
			if err := enc.WriteValue(entry); err != nil {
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
