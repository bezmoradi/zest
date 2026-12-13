package trace

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

const (
	fileMode     = 0o600
	openFlags    = os.O_WRONLY | os.O_CREATE | os.O_APPEND | syscall.O_NOFOLLOW
	kindMessage  = "message"
	maxPending   = 4 << 20
	fieldSession = "session_id"
)

type record struct {
	at     time.Time
	kind   string
	fields []any
}

type Writer struct {
	mu        sync.Mutex
	folder    string
	file      *os.File
	path      string
	session   string
	seen      map[string]bool
	pending   []record
	pendingSz int
	dropped   int
	err       error
}

var _ contracts.Tracer = (*Writer)(nil)

func New(folder string) *Writer {
	return &Writer{folder: folder, seen: map[string]bool{}}
}

func (w *Writer) Trace(kind string, fields ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := record{at: time.Now().UTC(), kind: kind, fields: fields}
	if w.file == nil {
		if w.pendingSz > maxPending {
			w.dropped++
			return
		}
		w.pending = append(w.pending, r)
		w.pendingSz += len(fmt.Sprint(fields...))
		return
	}
	w.write(r)
}

func (w *Writer) Start(sessionID string, fields ...any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.closeFile(); err != nil {
		return err
	}
	path := filepath.Join(w.folder, "trace-"+sessionID+".jsonl")
	f, err := os.OpenFile(path, openFlags, fileMode)
	if err != nil {
		return fmt.Errorf("opening the trace file %s: %w", path, err)
	}
	if err := f.Chmod(fileMode); err != nil {
		return errors.Join(fmt.Errorf("making the trace file %s private: %w", path, err), f.Close())
	}
	w.file, w.path, w.session, w.seen = f, path, sessionID, map[string]bool{}
	w.write(record{at: time.Now().UTC(), kind: "session", fields: fields})
	pending := w.pending
	w.pending, w.pendingSz = nil, 0
	for _, r := range pending {
		w.write(r)
	}
	if w.dropped > 0 {
		w.write(record{at: time.Now().UTC(), kind: "trace_dropped", fields: []any{"records", w.dropped, "reason", "more than 4 MiB of records came before the session started"}})
		w.dropped = 0
	}
	return w.err
}

func (w *Writer) Path() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.path
}

func (w *Writer) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return errors.Join(w.err, w.closeFile())
}

func (w *Writer) closeFile() error {
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	if err != nil {
		return fmt.Errorf("closing the trace file %s: %w", w.path, err)
	}
	return nil
}

func (w *Writer) write(r record) {
	if w.err != nil {
		return
	}
	if r.kind == kindMessage {
		hash := fieldValue(r.fields, "hash")
		if w.seen[hash] {
			return
		}
		w.seen[hash] = true
	}
	line, err := encode(r, w.session)
	if err != nil {
		w.err = fmt.Errorf("encoding a %s trace record: %w", r.kind, err)
		return
	}
	if _, err := w.file.Write(line); err != nil {
		w.err = fmt.Errorf("writing the trace file %s: %w", w.path, err)
	}
}

func fieldValue(fields []any, key string) string {
	for i := 0; i+1 < len(fields); i += 2 {
		if k, ok := fields[i].(string); ok && k == key {
			if v, ok := fields[i+1].(string); ok {
				return v
			}
		}
	}
	return ""
}

func encode(r record, session string) ([]byte, error) {
	var buf bytes.Buffer
	enc := jsontext.NewEncoder(&buf)
	tokens := []jsontext.Token{jsontext.BeginObject, jsontext.String("time"), jsontext.String(r.at.Format(time.RFC3339Nano)), jsontext.String("kind"), jsontext.String(r.kind)}
	if session != "" {
		tokens = append(tokens, jsontext.String(fieldSession), jsontext.String(session))
	}
	for _, t := range tokens {
		if err := enc.WriteToken(t); err != nil {
			return nil, err
		}
	}
	if len(r.fields)%2 != 0 {
		return nil, fmt.Errorf("the fields %v aren't key and value pairs", r.fields)
	}
	for i := 0; i < len(r.fields); i += 2 {
		key, ok := r.fields[i].(string)
		if !ok {
			return nil, fmt.Errorf("field %d's key is %T, not a string", i/2, r.fields[i])
		}
		if err := enc.WriteToken(jsontext.String(key)); err != nil {
			return nil, err
		}
		if err := writeValue(enc, r.fields[i+1]); err != nil {
			return nil, fmt.Errorf("field %s: %w", key, err)
		}
	}
	if err := enc.WriteToken(jsontext.EndObject); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeValue(enc *jsontext.Encoder, v any) error {
	switch v := v.(type) {
	case jsontext.Value:
		return enc.WriteValue(v)
	case time.Duration:
		return enc.WriteToken(jsontext.Int(v.Milliseconds()))
	case error:
		return enc.WriteToken(jsontext.String(v.Error()))
	}
	return json.MarshalEncode(enc, v)
}
