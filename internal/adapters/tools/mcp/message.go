package mcp

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"io"
	"slices"
)

type rewording struct {
	member func(depth int, name string) string
	text   func(depth int, member, text string) string
}

func reword(data []byte, by rewording) (jsontext.Value, error) {
	lenient := []jsontext.Options{jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)}
	in := jsontext.NewDecoder(bytes.NewReader(data), lenient...)
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out, lenient...)
	used := []map[string]bool{{}}
	member := []string{""}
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
		if parent == jsontext.KindBeginArray {
			member[depth] = ""
		}
		switch kind := token.Kind(); {
		case kind == jsontext.KindBeginObject || kind == jsontext.KindBeginArray:
			used = append(used, map[string]bool{})
			member = append(member, "")
		case kind == jsontext.KindEndObject || kind == jsontext.KindEndArray:
			used = used[:depth]
			member = member[:depth]
		case parent == jsontext.KindBeginObject && count%2 == 0:
			name := token.String()
			member[depth] = name
			reworded := by.member(depth, name)
			for reworded != name && used[depth][reworded] {
				reworded += hiddenMark
			}
			used[depth][reworded] = true
			token = jsontext.String(reworded)
		case kind == jsontext.KindString:
			token = jsontext.String(by.text(depth, member[depth], token.String()))
		case kind == jsontext.KindNumber:
			if number := token.String(); by.text(depth, member[depth], number) != number {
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
	below := func(depth int, text string) string {
		if depth <= envelopeDepth {
			return text
		}
		return p.hide(text)
	}
	return reword(data, rewording{
		member: below,
		text:   func(depth int, _, text string) string { return below(depth, text) },
	})
}

func (p *private) hideInValue(data []byte) (jsontext.Value, error) {
	return reword(data, rewording{
		member: func(_ int, name string) string { return p.hide(name) },
		text:   func(_ int, _, text string) string { return p.hide(text) },
	})
}

var proseMembers = []string{"description", "title"}

func (p *private) hideInSchema(data []byte) (jsontext.Value, error) {
	return reword(data, rewording{
		member: func(_ int, name string) string { return p.hideLong(name) },
		text: func(_ int, member, text string) string {
			if slices.Contains(proseMembers, member) {
				return p.hide(text)
			}
			return p.hideLong(text)
		},
	})
}
