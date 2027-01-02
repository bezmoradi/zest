package container

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/core/execution/domain"
	"github.com/bezmoradi/zest/internal/core/execution/ports"
)

const (
	createdBefore = 5 * time.Second
	createdAfter  = 2 * time.Minute
	podmanCreated = "2006-01-02 15:04:05.999999999 -0700 MST"
)

type InspectorConfig struct {
	Inner       ports.ProcessInspector
	SessionRoot string
	Env         func() []string
}

type Inspector struct {
	cfg  InspectorConfig
	mu   sync.Mutex
	done bool
	rt   Runtime
	root string
	err  error
}

var _ ports.ProcessInspector = (*Inspector)(nil)

func NewInspector(cfg InspectorConfig) *Inspector {
	return &Inspector{cfg: cfg}
}

func (i *Inspector) runtime(ctx context.Context) (Runtime, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.done {
		return i.rt, i.err
	}
	root, err := contain.Canonical(i.cfg.SessionRoot)
	if err != nil {
		return Runtime{}, fmt.Errorf("resolve the session root: %w", err)
	}
	rt, err := detect(ctx, root, i.cfg.Env)
	if err != nil && ctx.Err() != nil {
		return Runtime{}, err
	}
	i.rt, i.root, i.err, i.done = rt, root, err, true
	return rt, err
}

func (i *Inspector) Inspect(ctx context.Context, l domain.Launch) (domain.ProcessState, error) {
	_, names, err := i.containers(ctx, l)
	if err != nil {
		return 0, err
	}
	if len(names) > 0 {
		return domain.ProcessSame, nil
	}
	return i.cfg.Inner.Inspect(ctx, l)
}

func (i *Inspector) Terminate(ctx context.Context, l domain.Launch) error {
	rt, names, err := i.containers(ctx, l)
	if err != nil {
		return err
	}
	var failed []error
	for _, name := range names {
		failed = append(failed, rt.control("kill", name), rt.control("rm", "--force", name))
	}
	if _, left, err := i.containers(ctx, l); err != nil {
		return errors.Join(err, errors.Join(failed...))
	} else if len(left) > 0 {
		return errors.Join(fmt.Errorf("container %s is still running after %s was told to remove it", left[0], rt.Flavor), errors.Join(failed...))
	}
	return i.cfg.Inner.Terminate(ctx, l)
}

func (i *Inspector) containers(ctx context.Context, l domain.Launch) (Runtime, []string, error) {
	if !domain.ValidLaunch(l) {
		return Runtime{}, nil, fmt.Errorf("process group %d is not one Zest could have started", l.PGID)
	}
	rt, err := i.runtime(ctx)
	if err != nil {
		return Runtime{}, nil, fmt.Errorf("can't look for the command's container: %w", err)
	}
	found, err := rt.projectContainers(ctx, i.root, l.CallID, strconv.Itoa(l.PGID))
	if err != nil {
		return Runtime{}, nil, fmt.Errorf("can't look for the command's container: %w", err)
	}
	var names []string
	for _, name := range found {
		created, err := rt.output(ctx, infoTimeout, "inspect", "--format", "{{.Created}}", name)
		if err != nil {
			exists, lerr := rt.exists(name)
			if lerr != nil || exists {
				return Runtime{}, nil, errors.Join(fmt.Errorf("can't read when container %s was created: %w", name, err), lerr)
			}
			continue
		}
		at, ok := parseCreated(strings.TrimSpace(created))
		if !ok {
			return Runtime{}, nil, fmt.Errorf("can't read when container %s was created: %q", name, clean(created))
		}
		if at.After(l.StartTime.Add(-createdBefore)) && at.Before(l.StartTime.Add(createdAfter)) {
			names = append(names, name)
		}
	}
	return rt, names, nil
}

func parseCreated(s string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	if before, _, ok := strings.Cut(s, " m="); ok {
		s = before
	}
	if t, err := time.Parse(podmanCreated, s); err == nil {
		return t, true
	}
	return time.Time{}, false
}
