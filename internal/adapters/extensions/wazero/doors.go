package wazero

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/tetratelabs/wazero/api"
	experimentalsys "github.com/tetratelabs/wazero/experimental/sys"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

var errRequestTimedOut = errors.New("the extension's request timed out")

type requestTimer struct {
	mu      sync.Mutex
	timer   *time.Timer
	cancel  context.CancelCauseFunc
	left    time.Duration
	started time.Time
	paused  bool
	fired   bool
}

func newRequestTimer(parent context.Context, d time.Duration) (context.Context, *requestTimer, func()) {
	ctx, cancel := context.WithCancelCause(parent)
	t := &requestTimer{cancel: cancel, left: d, started: time.Now()}
	t.timer = time.AfterFunc(d, t.fire)
	return ctx, t, func() {
		t.timer.Stop()
		cancel(context.Canceled)
	}
}

func (t *requestTimer) fire() {
	t.mu.Lock()
	t.fired = true
	t.mu.Unlock()
	t.cancel(errRequestTimedOut)
}

func (t *requestTimer) Remaining() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.paused {
		return t.left
	}
	return max(t.left-time.Since(t.started), 0)
}

func (t *requestTimer) Pause() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.paused || t.fired {
		return
	}
	t.timer.Stop()
	t.left = max(t.left-time.Since(t.started), 0)
	t.paused = true
}

func (t *requestTimer) Resume(used time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.paused || t.fired {
		return
	}
	t.paused = false
	t.left -= used
	t.started = time.Now()
	if t.left <= 0 {
		t.fired = true
		go t.cancel(errRequestTimedOut)
		return
	}
	t.timer.Reset(t.left)
}

func (t *requestTimer) TimedOut() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.fired
}

type doorCall struct {
	session *Session
	scope   domain.DoorScope
	keeper  ports.DoorKeeper
	ext     domain.ActiveExtension
	timer   *requestTimer
	ops     int
	fatal   error

	ctx          context.Context
	realRoot     string
	files        fileLog
	sockets      netHandles
	asked        []string
	refusedPaths map[string]experimentalsys.Errno
	stateFull    bool
	modelCalls   int
	stateHeld    []*os.File
}

type doorAnswer struct {
	ok  map[string]any
	err *domain.DoorError
}

func refused(code, format string, args ...any) doorAnswer {
	return doorAnswer{err: &domain.DoorError{Code: code, Message: fmt.Sprintf(format, args...)}}
}

func (a doorAnswer) encode() []byte {
	var body map[string]any
	if a.err != nil {
		body = object(map[string]any{"error": object(map[string]any{"code": a.err.Code, "message": a.err.Message})})
	} else {
		body = object(map[string]any{"ok": object(a.ok)})
	}
	out, err := json.Marshal(body, json.Deterministic(true))
	if err != nil {
		panic(fmt.Errorf("encoding a door's answer failed: %w", err))
	}
	return out
}

func doorFunction(name string) api.GoModuleFunc {
	return func(ctx context.Context, mod api.Module, stack []uint64) {
		call := callOf(ctx)
		ptr, size := api.DecodeU32(stack[0]), api.DecodeU32(stack[1])
		data, ok := mod.Memory().Read(ptr, size)
		if !ok {
			panic(fmt.Errorf("zest.%s was given a request outside the extension's memory", name))
		}
		switch {
		case call.door == nil:
			call.pending = notInDescribe()
		case len(data) > domain.MaxDoorRequestBytes:
			call.pending = refused(domain.DoorTooLarge, "the request is %d bytes, over %d", len(data), domain.MaxDoorRequestBytes).encode()
		default:
			call.pending = call.door.handle(ctx, name, append([]byte(nil), data...)).encode()
		}
		stack[0] = api.EncodeU32(uint32(len(call.pending)))
	}
}

func (d *doorCall) handle(ctx context.Context, name string, data []byte) doorAnswer {
	if d.keeper == nil {
		return refused(domain.DoorFailed, "no door is open for this request")
	}
	if d.fatal != nil {
		return refused(domain.DoorFailed, "an earlier door use couldn't be recorded")
	}
	before := d.ops
	d.asked = nil
	answer := d.dispatch(ctx, name, data)
	if answer.err != nil && answer.err.Code == domain.DoorBadRequest && d.ops == before {
		return d.refuse(ctx, domain.DoorUse{Door: requestDoor(name, data), Argv: d.asked, Error: domain.DoorBadRequest, Message: answer.err.Message})
	}
	return answer
}

func (d *doorCall) dispatch(ctx context.Context, name string, data []byte) doorAnswer {
	switch name {
	case "exec":
		return d.exec(ctx, data)
	case "http":
		return d.http(ctx, data)
	case "net":
		return d.net(ctx, data)
	case "model":
		return d.model(ctx, data)
	case "user":
		return d.user(ctx, data)
	}
	return refused(domain.DoorFailed, "this Zest doesn't carry out zest.%s yet", name)
}

func requestDoor(name string, data []byte) permission.DoorKind {
	if name != "net" {
		return permission.DoorKind(name)
	}
	var req struct {
		Op string `json:"op"`
	}
	if json.Unmarshal(data, &req) == nil && (req.Op == domain.NetOpListen || req.Op == domain.NetOpAccept) {
		return permission.DoorNetListen
	}
	return permission.DoorNetConnect
}

func (d *doorCall) closed(ctx context.Context, door permission.DoorKind, use domain.DoorUse) (doorAnswer, bool) {
	if !d.scope.Closes(door) {
		return doorAnswer{}, false
	}
	use.Error, use.Message = domain.DoorReadOnly, "the door is closed in this conversation"
	return d.refuse(ctx, use), true
}

func (d *doorCall) operation() (doorAnswer, bool) {
	d.ops++
	if d.ops > domain.MaxDoorOperations {
		return refused(domain.DoorLimit, "this request already made %d recorded operations", domain.MaxDoorOperations), true
	}
	return doorAnswer{}, false
}

func (d *doorCall) refuse(ctx context.Context, use domain.DoorUse) doorAnswer {
	if a, over := d.operation(); over {
		return a
	}
	d.record(ctx, use)
	return refused(use.Error, "%s", use.Message)
}

func (d *doorCall) record(ctx context.Context, use domain.DoorUse) {
	use.Entry = d.ext.Name
	if err := d.keeper.Record(ctx, d.scope, use); err != nil {
		d.keepFatal(err)
	}
}

func (d *doorCall) storageFull() {
	if d.stateFull {
		return
	}
	d.stateFull = true
	d.record(context.WithoutCancel(d.ctx), domain.StorageFull(d.ext.Name))
}

func (d *doorCall) startState(top *grantTop) error {
	d.timer.Pause()
	held, err := top.state.start(d.ctx)
	d.timer.Resume(0)
	if err != nil {
		return fmt.Errorf("opening the state folder: %w", err)
	}
	d.stateHeld = append(d.stateHeld, held)
	return nil
}

func (d *doorCall) endState() {
	if d == nil {
		return
	}
	for _, f := range d.stateHeld {
		if err := unlockFile(f); err != nil {
			d.keepFatal(err)
		}
	}
	d.stateHeld = nil
}

func (d *doorCall) keepFatal(err error) {
	if d.fatal == nil {
		d.fatal = err
	}
}

func (d *doorCall) timeout(requested *int) (time.Duration, *domain.DoorError) {
	left := d.timer.Remaining()
	if requested == nil {
		return left, nil
	}
	if *requested < domain.MinDoorTimeout || *requested > domain.MaxDoorTimeout {
		return 0, &domain.DoorError{Code: domain.DoorBadRequest, Message: fmt.Sprintf("timeout_seconds is %d; it must be %d to %d", *requested, domain.MinDoorTimeout, domain.MaxDoorTimeout)}
	}
	return min(time.Duration(*requested)*time.Second, left), nil
}

func badRequest(err error) doorAnswer {
	return refused(domain.DoorBadRequest, "%s", wireProblem(err))
}
