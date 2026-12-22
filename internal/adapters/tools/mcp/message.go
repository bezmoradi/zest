package mcp

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"io"
)

func reword(data []byte, by func(depth int, text string) string) (jsontext.Value, error) {
	lenient := []jsontext.Options{jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)}
	in := jsontext.NewDecoder(bytes.NewReader(data), lenient...)
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out, lenient...)
	used := []map[string]bool{{}}
	for {
		depth := in.StackDepth()
		parent, count := in.StackIndex(depth)
		token, err := in.ReadToken()
		if errors.Is(err, io.EOF) {
			return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
		}
		if err != nil {
			return nil, err
		}
		switch kind := token.Kind(); {
		case kind == jsontext.KindBeginObject || kind == jsontext.KindBeginArray:
			used = append(used, map[string]bool{})
		case kind == jsontext.KindEndObject || kind == jsontext.KindEndArray:
			used = used[:depth]
		case parent == jsontext.KindBeginObject && count%2 == 0:
			name := token.String()
			reworded := by(depth, name)
			for reworded != name && used[depth][reworded] {
				reworded += hiddenMark
			}
			used[depth][reworded] = true
			token = jsontext.String(reworded)
		case kind == jsontext.KindString:
			token = jsontext.String(by(depth, token.String()))
		case kind == jsontext.KindNumber:
			if number := token.String(); by(depth, number) != number {
				token = jsontext.String(hiddenMark)
			}
		}
		if err := enc.WriteToken(token); err != nil {
			return nil, err
		}
	}
}

const envelopeDepth = 1

func (p *private) hideInMessage(data []byte) (jsontext.Value, error) {
	all := p.all()
	credentials := credentialsIn(all)
	return reword(data, func(depth int, text string) string {
		if depth <= envelopeDepth {
			return p.hide(text, credentials)
		}
		return p.hide(text, all)
	})
}
