package jsonl

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const maxIndexedLine = 1 << 20

var headFields = map[string]bool{"seq": true, "id": true, "parent_id": true, "time": true, "type": true}

type cappedLine struct {
	head      []byte
	complete  bool
	truncated bool
	size      int
}

func readCappedLine(r *bufio.Reader, limit int) (cappedLine, error) {
	var l cappedLine
	for {
		chunk, err := r.ReadSlice('\n')
		l.size += len(chunk)
		if room := limit + 1 - len(l.head); room > 0 {
			l.head = append(l.head, chunk[:min(len(chunk), room)]...)
		}
		switch {
		case err == nil:
			l.complete = true
			l.size--
			l.truncated = l.size > limit
			l.head = l.head[:min(l.size, limit)]
			return l, nil
		case errors.Is(err, bufio.ErrBufferFull):
		case errors.Is(err, io.EOF):
			l.truncated = l.size > limit
			l.head = l.head[:min(l.size, limit)]
			return l, nil
		default:
			return cappedLine{}, err
		}
	}
}

func longLineHead(head []byte) ([]byte, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(head))
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out)
	if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '{' {
		return nil, errors.Join(errors.New("the record isn't a JSON object"), err)
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return nil, err
	}
	for {
		key, err := dec.ReadToken()
		if err != nil || key.Kind() != '"' || !headFields[key.String()] {
			break
		}
		name := key.String()
		if err := enc.WriteToken(key); err != nil {
			return nil, err
		}
		value, err := dec.ReadValue()
		if err != nil {
			return nil, fmt.Errorf("the record's %s: %w", name, err)
		}
		if err := enc.WriteValue(value); err != nil {
			return nil, err
		}
	}
	if err := enc.WriteToken(jsontext.EndObject); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func longPromptLabel(size int) string {
	return "[a prompt of " + conversation.FormatSize(size) + "]"
}

func longEnvelope(lineNo int, l cappedLine, prevSeq int64, prevID string) (domain.Entry, error) {
	head, err := longLineHead(l.head)
	if err != nil {
		return domain.Entry{}, fmt.Errorf("%w: line %d: %w", domain.ErrDamaged, lineNo, err)
	}
	return checkedEntry(lineNo, head, prevSeq, prevID, decodeEnvelope)
}

func parseIndexed(r io.Reader) (domain.Loaded, error) {
	var loaded domain.Loaded
	br := bufio.NewReader(r)
	for lineNo := 1; ; lineNo++ {
		l, err := readCappedLine(br, maxIndexedLine)
		if err != nil {
			return domain.Loaded{}, fmt.Errorf("read line %d: %w", lineNo, err)
		}
		if !l.complete {
			if lineNo == 1 {
				return domain.Loaded{}, incompleteHeader(l.head)
			}
			loaded.DroppedBytes = l.size
			return loaded, nil
		}
		if !l.truncated {
			if err := parseLine(&loaded, lineNo, l.head); err != nil {
				return domain.Loaded{}, err
			}
			continue
		}
		if lineNo == 1 {
			return domain.Loaded{}, fmt.Errorf("%w: line 1: the header is longer than %s", domain.ErrDamaged, conversation.FormatSize(maxIndexedLine))
		}
		prevSeq, prevID := lastEntry(loaded.Entries)
		e, err := longEnvelope(lineNo, l, prevSeq, prevID)
		if err != nil {
			return domain.Loaded{}, err
		}
		loaded.Entries = append(loaded.Entries, e)
	}
}

func lastEntry(entries []domain.Entry) (seq int64, id string) {
	if len(entries) == 0 {
		return 0, ""
	}
	last := entries[len(entries)-1]
	return last.Seq, last.ID
}
