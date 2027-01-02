package wazero

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/tetratelabs/wazero/api"
	experimentalsys "github.com/tetratelabs/wazero/experimental/sys"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const base64Padding = 2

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
		t.cancel(errRequestTimedOut)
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
	request *domain.DoorRequest
	fatal   error

	ctx          context.Context
	realRoot     string
	files        domain.DoorFiles
	sockets      netHandles
	asked        []string
	refusedPaths map[string]experimentalsys.Errno
	stateFull    bool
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
		if call.door == nil {
			call.pending = notInDescribe()
		} else {
			call.pending = call.door.handle(ctx, name, data).encode()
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
	before := d.request.Operations()
	d.asked = nil
	var answer doorAnswer
	if problem := domain.DoorPartRequest.Fits(len(data)); problem != nil {
		data = nil
		answer = doorAnswer{err: problem}
	} else {
		data = slices.Clone(data)
		answer = d.dispatch(ctx, name, data)
	}
	if refusal := d.request.Settle(before, answer.err); refusal != nil {
		return d.refusal(ctx, domain.DoorUse{Door: requestDoor(name, data), Argv: d.asked}, refusal)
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

func (d *doorCall) refusal(ctx context.Context, use domain.DoorUse, refusal *domain.DoorRefusal) doorAnswer {
	if !refusal.Unrecorded {
		use.Error, use.Message = refusal.Problem.Code, refusal.Problem.Message
		d.record(ctx, use)
	}
	return doorAnswer{err: &refusal.Problem}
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

func decoded(field, text string, part domain.DoorPart) ([]byte, *domain.DoorError) {
	if problem := part.FitsAtLeast(base64.StdEncoding.DecodedLen(len(text)) - base64Padding); problem != nil {
		return nil, problem
	}
	data, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, refused(domain.DoorBadRequest, "%s isn't base64: %s", field, err.Error()).err
	}
	return data, part.Fits(len(data))
}

func badRequest(err error) doorAnswer {
	return refused(domain.DoorBadRequest, "%s", wireProblem(err))
}
