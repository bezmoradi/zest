package trace

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

const (
	fileMode     = 0o600
	openFlags    = os.O_RDWR | os.O_CREATE | os.O_APPEND | syscall.O_NOFOLLOW
	kindMessage  = "message"
	kindRequest  = "request"
	fieldBody    = "body"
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
	earlier   error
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
	w.earlier, w.err = errors.Join(w.earlier, w.err), nil
	path := FilePath(w.folder, sessionID)
	f, err := os.OpenFile(path, openFlags, fileMode)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return fmt.Errorf("the trace file %s is a symbolic link, which Zest doesn't follow", path)
		}
		return fmt.Errorf("opening the trace file %s: %w", path, err)
	}
	if err := f.Chmod(fileMode); err != nil {
		return errors.Join(fmt.Errorf("making the trace file %s private: %w", path, err), f.Close())
	}
	if err := endLine(f); err != nil {
		return errors.Join(fmt.Errorf("ending the last line of the trace file %s: %w", path, err), f.Close())
	}
	w.file, w.path, w.session, w.seen = f, path, sessionID, writtenMessages(f)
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
	return nil
}

func (w *Writer) Path() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.path
}

func (w *Writer) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return errors.Join(w.earlier, w.err)
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return errors.Join(w.earlier, w.err, w.closeFile())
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
	if r.kind == kindRequest {
		r = w.splitRequest(r)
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
		line, err = encode(record{at: r.at, kind: "trace_error", fields: []any{"error", fmt.Sprintf("a %s record couldn't be written: %v", r.kind, err)}}, w.session)
	}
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
	enc := jsontext.NewEncoder(&buf, jsontext.AllowInvalidUTF8(true))
	tokens := []jsontext.Token{jsontext.BeginObject, jsontext.String("time"), jsontext.String(r.at.Format(time.RFC3339Nano)), jsontext.String("kind"), jsontext.String(r.kind)}
	if session != "" && fieldValue(r.fields, fieldSession) == "" {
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
		if _, content := r.fields[i+1].(contracts.Content); content {
			continue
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

func (w *Writer) splitRequest(r record) record {
	scope := scopeFields(r.fields)
	fields := make([]any, 0, len(r.fields))
	for i := 0; i+1 < len(r.fields); i += 2 {
		body, isBody := r.fields[i+1].(jsontext.Value)
		key, isKey := r.fields[i].(string)
		if !isKey || key != fieldBody || !isBody {
			fields = append(fields, r.fields[i], r.fields[i+1])
			continue
		}
		traced, messages, err := splitMessages(body)
		if err != nil {
			w.write(record{at: r.at, kind: "trace_error", fields: append(scope, "error", "the request body couldn't be split into messages: "+err.Error())})
			fields = append(fields, fieldBody, body)
			continue
		}
		for _, m := range messages {
			w.write(record{at: r.at, kind: kindMessage, fields: append(append([]any(nil), scope...), "hash", m.hash, "message", m.raw)})
		}
		fields = append(fields, fieldBody, traced)
	}
	return record{at: r.at, kind: r.kind, fields: fields}
}

func scopeFields(fields []any) []any {
	var scope []any
	for i := 0; i+1 < len(fields); i += 2 {
		if key, ok := fields[i].(string); ok && (key == "run_id" || key == "parent_call_id") {
			scope = append(scope, fields[i], fields[i+1])
		}
	}
	return scope
}

func FilePath(folder, sessionID string) string {
	return filepath.Join(folder, "trace-"+sessionID+".jsonl")
}

func Remove(folder, sessionID string) error {
	path := FilePath(folder, sessionID)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("deleting the trace file %s: %w", path, err)
	}
	return nil
}

func writtenMessages(f *os.File) map[string]bool {
	seen := map[string]bool{}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return seen
	}
	marker := []byte(`"kind":"` + kindMessage + `"`)
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if bytes.Contains(line, marker) {
			var rec struct {
				Kind string `json:"kind"`
				Hash string `json:"hash"`
			}
			if json.Unmarshal(line, &rec) == nil && rec.Kind == kindMessage && strings.HasPrefix(rec.Hash, hashPrefix) {
				seen[rec.Hash] = true
			}
		}
		if err != nil {
			return seen
		}
	}
}

func endLine(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return nil
	}
	last := make([]byte, 1)
	if _, err := f.ReadAt(last, info.Size()-1); err != nil {
		return err
	}
	if last[0] == '\n' {
		return nil
	}
	_, err = f.Write([]byte{'\n'})
	return err
}
