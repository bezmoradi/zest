package wazero

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
)

const (
	compileDeadline = 10 * time.Second
	modTimeLayout   = "2006-01-02 15:04"
)

type Loader struct {
	once     sync.Once
	runtime  wazero.Runtime
	wasi     map[string]funcType
	startErr error
	compiles chan struct{}
	lateMu   sync.Mutex
	late     error
}

var _ ports.ExtensionLoader = (*Loader)(nil)

func New() *Loader {
	return &Loader{compiles: make(chan struct{}, 1)}
}

func runtimeConfig() wazero.RuntimeConfig {
	return wazero.NewRuntimeConfigInterpreter().
		WithCoreFeatures(api.CoreFeaturesV2).
		WithCloseOnContextDone(true).
		WithDebugInfoEnabled(false).
		WithMemoryLimitPages(maxInitialPages)
}

func (l *Loader) start(ctx context.Context) error {
	l.once.Do(func() {
		ctx := context.WithoutCancel(ctx)
		r := wazero.NewRuntimeWithConfig(ctx, runtimeConfig())
		compiled, err := wasi_snapshot_preview1.NewBuilder(r).Compile(ctx)
		if err != nil {
			l.startErr = fmt.Errorf("starting the WebAssembly runtime: %w", err)
			return
		}
		l.wasi = map[string]funcType{}
		for name, def := range compiled.ExportedFunctions() {
			l.wasi[name] = funcType{params: def.ParamTypes(), results: def.ResultTypes()}
		}
		if err := compiled.Close(ctx); err != nil {
			l.startErr = fmt.Errorf("reading WASI's functions: %w", err)
			return
		}
		if _, err := wasi_snapshot_preview1.NewBuilder(r).Instantiate(ctx); err != nil {
			l.startErr = fmt.Errorf("starting WASI: %w", err)
			return
		}
		if err := instantiateHost(ctx, r); err != nil {
			l.startErr = fmt.Errorf("starting the zest host module: %w", err)
			return
		}
		l.runtime = r
	})
	return l.startErr
}

func (l *Loader) Load(ctx context.Context, name, module, pin string) (_ domain.LoadedExtension, err error) {
	l.lateMu.Lock()
	late := l.late
	l.late = nil
	l.lateMu.Unlock()
	if late != nil {
		return domain.LoadedExtension{}, late
	}
	file, err := readModule(module)
	if err != nil {
		return domain.LoadedExtension{}, refusal(name, err)
	}
	sum := sha256.Sum256(file.data)
	hash := hex.EncodeToString(sum[:])
	if pin != "" && pin != hash {
		return domain.LoadedExtension{}, domain.RefuseExtension(name, "%s changed since it was pinned (pinned %s, now %s, modified %s). If you rebuilt it, run zest extension pin %s; if you didn't, something else changed it", module, pin, hash, file.modTime.Local().Format(modTimeLayout), name)
	}
	info, err := preparse(file.data)
	if err != nil {
		return domain.LoadedExtension{}, refusal(name, err)
	}
	if err := l.start(ctx); err != nil {
		return domain.LoadedExtension{}, err
	}
	if err := checkShape(info, l.wasi); err != nil {
		return domain.LoadedExtension{}, refusal(name, err)
	}
	compiled, err := l.compile(ctx, name, file.data)
	if err != nil {
		return domain.LoadedExtension{}, err
	}
	defer func() {
		if cerr := compiled.Close(ctx); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the compiled module of %s: %w", name, cerr))
		}
	}()
	description, err := l.describe(ctx, name, compiled)
	if err != nil {
		return domain.LoadedExtension{}, err
	}
	if err := undeclaredImport(info, description.Doors); err != nil {
		return domain.LoadedExtension{}, refusal(name, err)
	}
	if pages := uint64(description.Resources.MemoryMiB) * pagesPerMiB; uint64(info.initialPages) > pages {
		return domain.LoadedExtension{}, domain.RefuseExtension(name, "its memory starts at %d MiB, more than its memory_mib of %d", uint64(info.initialPages)/pagesPerMiB, description.Resources.MemoryMiB)
	}
	return domain.LoadedExtension{Description: description, SHA256: hash, Module: file.data, ModTime: file.modTime}, nil
}

func refusal(name string, err error) error {
	if shape, ok := errors.AsType[*shapeError](err); ok {
		return domain.RefuseExtension(name, "%s", shape.problem)
	}
	return err
}

type compileResult struct {
	module wazero.CompiledModule
	err    error
}

func (l *Loader) compile(ctx context.Context, name string, data []byte) (wazero.CompiledModule, error) {
	select {
	case l.compiles <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	done := make(chan compileResult, 1)
	go func() {
		defer func() { <-l.compiles }()
		module, err := l.runtime.CompileModule(context.WithoutCancel(ctx), data)
		done <- compileResult{module: module, err: err}
	}()
	timer := time.NewTimer(compileDeadline)
	defer timer.Stop()
	select {
	case result := <-done:
		if result.err != nil {
			return nil, domain.RefuseExtension(name, "can't be compiled: %v", result.err)
		}
		return result.module, nil
	case <-timer.C:
		go func() {
			result := <-done
			if result.err != nil {
				return
			}
			if cerr := result.module.Close(context.WithoutCancel(ctx)); cerr != nil {
				l.lateMu.Lock()
				l.late = fmt.Errorf("closing the compiled module of %s after its compile timed out: %w", name, cerr)
				l.lateMu.Unlock()
			}
		}()
		return nil, domain.ExtensionDidNotStart(name, reasonTimedOut, "took longer than %s to compile", compileDeadline)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
