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

	"github.com/bezmoradi/zest/internal/adapters/extensions/network"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	compileDeadline = 10 * time.Second
	instancesAtOnce = 4
)

type Loader struct {
	once     sync.Once
	runtime  wazero.Runtime
	wasi     map[string]funcType
	startErr error
	compiles chan struct{}
	lateMu   sync.Mutex
	late     error
	slots    chan struct{}
	declared sync.Map
	proxy    network.ProxyFunc
	named    network.ProxyNaming
	git      permission.GitFiles
}

var _ ports.ExtensionLoader = (*Loader)(nil)

func New(proxy network.ProxyFunc, named network.ProxyNaming, git permission.GitFiles) *Loader {
	return &Loader{proxy: proxy, named: named, git: git, compiles: make(chan struct{}, 1), slots: make(chan struct{}, instancesAtOnce)}
}

func runtimeConfig() wazero.RuntimeConfig {
	return wazero.NewRuntimeConfigInterpreter().
		WithCoreFeatures(api.CoreFeaturesV2).
		WithCloseOnContextDone(true).
		WithDebugInfoEnabled(false)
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
	file, hash, err := l.readPinned(name, module, pin)
	if err != nil {
		return domain.LoadedExtension{}, err
	}
	loaded, compiled, err := l.load(ctx, name, file, hash)
	if compiled != nil {
		if cerr := compiled.Close(ctx); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the compiled module of %s: %w", name, cerr))
		}
	}
	return loaded, err
}

func (l *Loader) readPinned(name, module, pin string) (moduleFile, string, error) {
	l.lateMu.Lock()
	late := l.late
	l.late = nil
	l.lateMu.Unlock()
	if late != nil {
		return moduleFile{}, "", late
	}
	file, err := readModule(module)
	if err != nil {
		return moduleFile{}, "", refusal(name, err)
	}
	sum := sha256.Sum256(file.data)
	hash := hex.EncodeToString(sum[:])
	if pin != "" && pin != hash {
		return moduleFile{}, "", domain.RefuseExtension(name, "%s changed since it was pinned; if you rebuilt it, run `zest extension pin %s`", module, name)
	}
	return file, hash, nil
}

func (l *Loader) load(ctx context.Context, name string, file moduleFile, hash string) (domain.LoadedExtension, wazero.CompiledModule, error) {
	info, err := preparse(file.data)
	if err != nil {
		return domain.LoadedExtension{}, nil, refusal(name, err)
	}
	if err := l.start(ctx); err != nil {
		return domain.LoadedExtension{}, nil, err
	}
	if err := checkShape(info, l.wasi); err != nil {
		return domain.LoadedExtension{}, nil, refusal(name, err)
	}
	compiled, err := l.compile(ctx, name, file.data)
	if err != nil {
		return domain.LoadedExtension{}, nil, err
	}
	description, err := l.describe(ctx, name, compiled)
	if err == nil {
		err = undeclaredImport(info, description.Doors)
		if err != nil {
			err = refusal(name, err)
		}
	}
	if pages := uint64(description.Resources.MemoryMiB) * pagesPerMiB; err == nil && uint64(info.initialPages) > pages {
		err = domain.RefuseExtension(name, "its memory starts at %d MiB, more than its memory_mib of %d", uint64(info.initialPages)/pagesPerMiB, description.Resources.MemoryMiB)
	}
	if err == nil {
		l.declared.Store(hash, description)
	}
	return domain.LoadedExtension{Description: description, SHA256: hash, Module: file.data, ModTime: file.modTime}, compiled, err
}

func (l *Loader) Declared(hash string) (domain.ExtensionDescription, bool) {
	kept, _ := l.declared.Load(hash)
	description, known := kept.(domain.ExtensionDescription)
	return description, known
}

func refusal(name string, err error) error {
	if shape, ok := errors.AsType[*shapeError](err); ok {
		if shape.cut {
			return domain.RefuseExtension(name, "the module is damaged or incomplete: %s; build or download it again", shape.problem)
		}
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
	defer func() { <-l.compiles }()
	done := make(chan compileResult, 1)
	go func() {
		module, err := l.runtime.CompileModule(context.WithoutCancel(ctx), data)
		done <- compileResult{module: module, err: err}
	}()
	timer := time.NewTimer(compileDeadline)
	defer timer.Stop()
	select {
	case result := <-done:
		if result.err != nil {
			return nil, domain.RefuseExtension(name, "can't be compiled: %s", domain.ExtensionShown(result.err.Error()))
		}
		return result.module, nil
	case <-timer.C:
		go l.closeLate(ctx, name, done)
		return nil, domain.ExtensionDidNotStart(name, "took longer than %s to compile", compileDeadline)
	case <-ctx.Done():
		go l.closeLate(ctx, name, done)
		return nil, ctx.Err()
	}
}

func (l *Loader) closeLate(ctx context.Context, name string, done <-chan compileResult) {
	result := <-done
	if result.err != nil {
		return
	}
	if err := result.module.Close(context.WithoutCancel(ctx)); err != nil {
		l.lateMu.Lock()
		l.late = fmt.Errorf("closing the compiled module of %s after Zest stopped waiting for its compile: %w", name, err)
		l.lateMu.Unlock()
	}
}
