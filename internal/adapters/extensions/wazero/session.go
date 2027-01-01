package wazero

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tetratelabs/wazero"

	"github.com/bezmoradi/zest/internal/adapters/extensions/network"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
)

const (
	minAnswerBytes  = 1 << 20
	answerPerOutput = 8
	maxCheckText    = 500
)

type kept struct {
	compiled    wazero.CompiledModule
	description domain.ExtensionDescription
	users       int
	retired     bool
}

type Session struct {
	loader    *Loader
	mu        sync.Mutex
	kept      map[string]*kept
	web       *network.Web
	hidden    hiddenFolders
	folders   map[string]*grantTop
	isolation map[string]isolation
}

var (
	_ ports.ExtensionLoader = (*Session)(nil)
	_ ports.FilterRunner    = (*Session)(nil)
	_ ports.CheckRunner     = (*Session)(nil)
)

func (l *Loader) NewSession() *Session {
	return &Session{
		loader: l, kept: map[string]*kept{}, web: network.NewWeb(l.proxy, l.named),
		folders: map[string]*grantTop{}, isolation: map[string]isolation{},
	}
}

func (s *Session) Load(ctx context.Context, name, module, pin string) (domain.LoadedExtension, error) {
	file, hash, err := s.loader.readPinned(name, module, pin)
	if err != nil {
		return domain.LoadedExtension{}, err
	}
	key := keptKey(name, hash)
	if description, ok := s.keepUsing(key); ok {
		return domain.LoadedExtension{Description: description, SHA256: hash, Module: file.data, ModTime: file.modTime}, nil
	}
	loaded, compiled, err := s.loader.load(ctx, name, file, hash)
	if err != nil {
		if compiled != nil {
			err = errors.Join(err, compiled.Close(ctx))
		}
		return loaded, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if k, ok := s.kept[key]; ok {
		k.retired = false
		return loaded, compiled.Close(ctx)
	}
	s.kept[key] = &kept{compiled: compiled, description: loaded.Description}
	return loaded, nil
}

func (s *Session) keepUsing(key string) (domain.ExtensionDescription, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.kept[key]
	if !ok {
		return domain.ExtensionDescription{}, false
	}
	k.retired = false
	return k.description, true
}

func (s *Session) Keep(ctx context.Context, active []domain.ActiveExtension) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	wanted := map[string]bool{}
	for _, e := range active {
		wanted[keptKey(e.Name, e.SHA256)] = true
	}
	var errs []error
	for key, k := range s.kept {
		if wanted[key] {
			continue
		}
		k.retired = true
		errs = append(errs, s.closeUnused(ctx, key, k))
	}
	return errors.Join(errs...)
}

func (s *Session) closeUnused(ctx context.Context, key string, k *kept) error {
	if !k.retired || k.users > 0 {
		return nil
	}
	delete(s.kept, key)
	if err := k.compiled.Close(ctx); err != nil {
		return fmt.Errorf("closing the compiled module of %s: %w", key, err)
	}
	return nil
}

func realOr(dir string) string {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return dir
	}
	return real
}

func keptKey(name, sha string) string { return name + "@" + sha }

func (s *Session) module(e domain.ActiveExtension) (kept, func(context.Context) error, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := keptKey(e.Name, e.SHA256)
	k, ok := s.kept[key]
	if !ok || k.retired {
		return kept{}, nil, &domain.RunError{Reason: domain.ReasonNotStarted, Detail: "it isn't loaded in this process"}
	}
	k.users++
	return *k, func(ctx context.Context) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		k.users--
		return s.closeUnused(ctx, key, k)
	}, nil
}

func (s *Session) run(ctx context.Context, scope domain.DoorScope, doors ports.DoorKeeper, e domain.ActiveExtension, kind string, payload map[string]any, limit int) (_ jsontext.Value, err error) {
	k, release, err := s.module(e)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, release(context.WithoutCancel(ctx)))
	}()
	request := object(map[string]any{
		"abi":        domain.ExtensionABI,
		"revision":   domain.ExtensionRevision,
		"request":    kind,
		"session_id": scope.SessionID,
		kind:         object(payload),
	})
	stdin, err := json.Marshal(request, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("encoding the %s request for %s: %w", kind, e.Name, err)
	}
	if !domain.DrawsOnScreen(kind) {
		select {
		case s.loader.slots <- struct{}{}:
		case <-ctx.Done():
			return nil, &domain.RunError{Reason: domain.ReasonCancelled, Detail: "it was cancelled before it started", BeforeStart: true}
		}
		defer func() { <-s.loader.slots }()
	}
	timeout := time.Duration(k.description.Resources.TimeoutSeconds) * time.Second
	runCtx, timer, stop := newRequestTimer(ctx, timeout)
	defer stop()
	door := &doorCall{session: s, scope: scope, keeper: doors, ext: e, timer: timer, request: domain.NewDoorRequest(e, scope), ctx: ctx, realRoot: realOr(scope.Root)}
	stdout := &capturedOutput{limit: limit}
	memory := uint64(k.description.Resources.MemoryMiB) << 20
	if err := runInstance(runCtx, s.loader.runtime, k.compiled, e, door, memory, append(stdin, '\n'), stdout); err != nil {
		failure, ok := errors.AsType[*runFailure](err)
		switch {
		case ctx.Err() != nil:
			return nil, &domain.RunError{Reason: domain.ReasonCancelled, Detail: "it was cancelled"}
		case ok && failure.reason == domain.ReasonTimedOut:
			return nil, &domain.RunError{Reason: domain.ReasonTimedOut, Detail: fmt.Sprintf("timed out after %s", domain.FormatDuration(timeout))}
		case ok:
			return nil, &domain.RunError{Reason: failure.reason, Detail: failure.detail}
		}
		return nil, err
	}
	if stdout.overflow {
		return nil, &domain.RunError{Reason: domain.ReasonOutputTooLarge, Detail: fmt.Sprintf("it wrote more than %s to stdout", domain.ByteCount(stdout.limit))}
	}
	return answerOf(stdout.data, kind)
}

func answerLimit(textBytes int) int {
	return max(minAnswerBytes, answerPerOutput*textBytes)
}

func badOutput(format string, args ...any) error {
	return &domain.RunError{Reason: domain.ReasonBadOutput, Detail: "it answered badly: " + firstLine(fmt.Sprintf(format, args...))}
}

func answerOf(out []byte, kind string) (jsontext.Value, error) {
	data := bytes.Trim(out, " \t\r\n")
	if len(data) == 0 || data[0] != '{' {
		return nil, badOutput("its answer isn't one JSON object")
	}
	var top map[string]jsontext.Value
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, badOutput("%s", wireProblem(err))
	}
	abi, ok := top["abi"]
	if !ok || string(abi) != fmt.Sprint(domain.ExtensionABI) {
		return nil, badOutput("its answer has no \"abi\": %d", domain.ExtensionABI)
	}
	if len(top) != 2 {
		return nil, badOutput("its answer must hold \"abi\" and one of %q or \"error\"", kind)
	}
	if raw, ok := top["error"]; ok {
		var e errorWire
		if err := strict(raw, &e); err != nil || e.Message == nil {
			return nil, badOutput("its error isn't {\"message\": \"...\"}")
		}
		if n := len(*e.Message); n == 0 || n > maxErrorMessageBytes {
			return nil, badOutput("its error message is %d bytes; it must be 1 to %d", n, maxErrorMessageBytes)
		}
		return nil, &domain.RunError{Reason: domain.ReasonError, Detail: "it answered an error: " + firstLine(*e.Message)}
	}
	raw, ok := top[kind]
	if !ok {
		return nil, badOutput("its answer holds neither %q nor \"error\"", kind)
	}
	if string(raw) == "null" {
		return nil, badOutput("%q is null", kind)
	}
	return raw, nil
}

func noiseKey() (string, jsontext.Value) {
	entry := noise()
	key, value, _ := strings.Cut(entry, ":")
	return strings.Trim(key, `"`), jsontext.Value(value)
}

func object(fields map[string]any) map[string]any {
	key, value := noiseKey()
	fields[key] = value
	return fields
}

func stream(s domain.RawStream) map[string]any {
	return object(map[string]any{"head": s.Head, "tail": s.Tail, "omitted_bytes": s.Omitted(), "total_bytes": s.Total})
}

func oneLine(text string, what string) error {
	if n := len(text); n == 0 || n > maxCheckText {
		return badOutput("its %s is %d bytes; it must be 1 to %d", what, n, maxCheckText)
	}
	if strings.ContainsAny(text, "\r\n") {
		return badOutput("its %s isn't one line", what)
	}
	if !utf8.ValidString(text) {
		return badOutput("its %s isn't UTF-8", what)
	}
	return nil
}

func wireProblem(err error) string {
	if se, ok := errors.AsType[*json.SemanticError](err); ok {
		where := string(se.JSONPointer)
		if where == "" {
			where = "/"
		}
		switch {
		case errors.Is(se.Err, json.ErrUnknownName):
			return "unknown member " + where
		case se.JSONKind != 0:
			return fmt.Sprintf("%s holds a %s where it may not", where, se.JSONKind)
		}
		return fmt.Sprintf("%s: %v", where, se.Err)
	}
	if syn, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
		return fmt.Sprintf("invalid JSON at byte %d: %v", syn.ByteOffset, syn.Err)
	}
	return err.Error()
}
