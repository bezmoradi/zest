package wazero

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/experimental/sysfs"
	"github.com/tetratelabs/wazero/sys"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	pageBytes       = 64 << 10
	pagesPerMiB     = (1 << 20) / pageBytes
	extensionArg    = "zest-extension"
	stderrKeptBytes = 4 << 10
	noiseKeyDigits  = 8
	noiseIntRange   = 100
)

type cappedMemory struct {
	limit   uint64
	buf     []byte
	refused *atomic.Bool
}

func (m *cappedMemory) Reallocate(size uint64) []byte {
	if size > m.limit {
		m.refused.Store(true)
		return nil
	}
	if size <= uint64(cap(m.buf)) {
		m.buf = m.buf[:size]
		return m.buf
	}
	grown := make([]byte, size, min(max(size, 2*uint64(cap(m.buf))), m.limit))
	copy(grown, m.buf)
	m.buf = grown
	return m.buf
}

func (m *cappedMemory) Free() { m.buf = nil }

func instanceContext(ctx context.Context, limit uint64) (context.Context, *atomic.Bool) {
	refused := &atomic.Bool{}
	allocator := experimental.MemoryAllocatorFunc(func(_, _ uint64) experimental.LinearMemory {
		return &cappedMemory{limit: limit, refused: refused}
	})
	return experimental.WithMemoryAllocator(ctx, allocator), refused
}

type capturedOutput struct {
	limit    int
	data     []byte
	overflow bool
}

func (c *capturedOutput) Write(p []byte) (int, error) {
	room := c.limit - len(c.data)
	kept := p
	if len(p) > room {
		c.overflow = true
		kept = p[:max(room, 0)]
	}
	c.data = append(c.data, kept...)
	return len(p), nil
}

func (c *capturedOutput) wholeWords() []byte {
	if !c.overflow {
		return c.data
	}
	if lastWord := bytes.LastIndexFunc(c.data, unicode.IsSpace); lastWord >= 0 {
		return c.data[:lastWord]
	}
	return c.data
}

type runFailure struct {
	reason string
	detail string
}

func (f *runFailure) Error() string { return f.detail }

func runInstance(ctx context.Context, r wazero.Runtime, compiled wazero.CompiledModule, e domain.ActiveExtension, door *doorCall, limitBytes uint64, stdin []byte, stdout *capturedOutput) error {
	ctx, refused := instanceContext(context.WithValue(ctx, callKey{}, &hostCall{door: door}), limitBytes)
	stderr := &capturedOutput{limit: stderrKeptBytes}
	config := wazero.NewModuleConfig().
		WithName("").
		WithArgs(extensionArg).
		WithStdin(newRequestReader(stdin)).
		WithStdout(stdout).
		WithStderr(stderr)
	config, err := applyGrants(ctx, config, e, door)
	if err != nil {
		door.endState()
		return &runFailure{reason: domain.ReasonNotStarted, detail: err.Error()}
	}
	module, err := r.InstantiateModule(ctx, compiled, config)
	if err == nil {
		err = ctx.Err()
	}
	door.closeSockets(context.WithoutCancel(ctx))
	door.recordFiles(context.WithoutCancel(ctx))
	door.endState()
	if module != nil {
		if cerr := module.Close(context.WithoutCancel(ctx)); cerr != nil {
			err = errors.Join(err, cerr)
		}
	}
	if door != nil && door.fatal != nil {
		return door.fatal
	}
	if err == nil {
		return nil
	}
	detail := firstLine(string(stderr.wholeWords()))
	exit, isExit := errors.AsType[*sys.ExitError](err)
	switch {
	case ctx.Err() != nil:
		return &runFailure{reason: domain.ReasonTimedOut, detail: "it didn't finish in time"}
	case refused.Load():
		return &runFailure{reason: domain.ReasonOutOfMemory, detail: withDetail("it ran out of memory", detail)}
	case isExit:
		return &runFailure{reason: domain.ReasonExitCode, detail: withDetail(fmt.Sprintf("it exited with code %d", exit.ExitCode()), detail)}
	}
	return &runFailure{reason: domain.ReasonTrap, detail: withDetail("it crashed: "+firstLine(rootCause(err).Error()), detail)}
}

func rootCause(err error) error {
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(inner) {
		err = inner
	}
	return err
}

func applyGrants(ctx context.Context, config wazero.ModuleConfig, e domain.ActiveExtension, door *doorCall) (wazero.ModuleConfig, error) {
	for _, v := range e.Env {
		config = config.WithEnv(v.Name, v.Value)
	}
	if e.Holds(permission.DoorClock) {
		config = config.WithSysWalltime().WithSysNanotime().WithNanosleep(func(ns int64) {
			timer := time.NewTimer(time.Duration(ns))
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
			}
		})
	} else {
		clock := newFakeClock()
		config = config.
			WithWalltime(clock.walltime, sys.ClockResolution(time.Microsecond)).
			WithNanotime(clock.nanotime, sys.ClockResolution(time.Nanosecond)).
			WithNanosleep(clock.sleep)
	}
	if e.Holds(permission.DoorRandom) {
		config = config.WithRandSource(rand.Reader)
	}
	if door == nil || len(e.Folders) == 0 {
		return config, nil
	}
	mounts := wazero.NewFSConfig()
	for _, f := range e.Folders {
		g, err := door.session.grantFS(f, door)
		if err != nil {
			return config, err
		}
		if g.top.own {
			if err := door.startState(g.top); err != nil {
				return config, err
			}
		}
		sysMounts, ok := mounts.(sysfs.FSConfig)
		if !ok {
			return config, errors.New("this wazero can't mount Zest's own file system")
		}
		mounts = sysMounts.WithSysFSMount(g, f.Mount)
	}
	return config.WithFSConfig(mounts), nil
}

func withDetail(what, stderr string) string {
	if stderr == "" {
		return what
	}
	return what + "; it printed: " + stderr
}

type requestReader struct {
	data []byte
}

func newRequestReader(data []byte) *requestReader { return &requestReader{data: data} }

func (r *requestReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

type callKey struct{}

type hostCall struct {
	pending []byte
	door    *doorCall
}

func instantiateHost(ctx context.Context, r wazero.Runtime) error {
	b := r.NewHostModuleBuilder(hostModule)
	i32 := []api.ValueType{api.ValueTypeI32, api.ValueTypeI32}
	out := []api.ValueType{api.ValueTypeI32}
	b.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(hostResultCall), i32, out).Export(hostResult)
	for name := range hostDoors {
		b.NewFunctionBuilder().WithGoModuleFunction(doorFunction(name), i32, out).Export(name)
	}
	_, err := b.Instantiate(ctx)
	return err
}

func callOf(ctx context.Context) *hostCall {
	call, ok := ctx.Value(callKey{}).(*hostCall)
	if !ok {
		panic(errors.New("a zest host function ran outside an extension request"))
	}
	return call
}

func hostResultCall(ctx context.Context, mod api.Module, stack []uint64) {
	call := callOf(ctx)
	ptr, size := api.DecodeU32(stack[0]), api.DecodeU32(stack[1])
	if call.pending == nil {
		panic(errors.New("zest.result was called with no response pending"))
	}
	if size < uint32(len(call.pending)) {
		panic(errors.New("zest.result was given a buffer shorter than the pending response"))
	}
	if !mod.Memory().Write(ptr, call.pending) {
		panic(errors.New("zest.result was given a buffer outside the extension's memory"))
	}
	stack[0] = api.EncodeU32(uint32(len(call.pending)))
	call.pending = nil
}

func notInDescribe() []byte {
	return refused(domain.DoorNotInDescribe, "no door is open while Zest asks the extension to describe itself").encode()
}

func noise() string {
	var seed [8]byte
	if _, err := rand.Read(seed[:]); err != nil {
		panic(fmt.Errorf("reading random bytes failed: %w", err))
	}
	key := binary.LittleEndian.Uint32(seed[:4])
	pick := binary.LittleEndian.Uint32(seed[4:])
	values := []string{fmt.Sprint(pick % noiseIntRange), `"x"`, `[7,"x"]`, `{}`, `true`}
	return fmt.Sprintf("\"_%0*x\":%s", noiseKeyDigits, key, values[pick%uint32(len(values))])
}
