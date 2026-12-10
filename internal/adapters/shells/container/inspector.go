package container

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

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
	Env         []string
	Runtimes    []string
}

type Inspector struct {
	cfg  InspectorConfig
	once sync.Once
	rt   Runtime
	err  error
}

var _ ports.ProcessInspector = (*Inspector)(nil)

func NewInspector(cfg InspectorConfig) *Inspector {
	return &Inspector{cfg: cfg}
}

func (i *Inspector) runtime(ctx context.Context) (Runtime, error) {
	i.once.Do(func() {
		root, err := canonical(i.cfg.SessionRoot)
		if err != nil {
			i.err = fmt.Errorf("resolve the session root: %w", err)
			return
		}
		i.rt, i.err = detect(ctx, i.cfg.Runtimes, root, i.cfg.Env)
	})
	return i.rt, i.err
}

func (i *Inspector) Inspect(l domain.Launch) (domain.ProcessState, error) {
	names, err := i.containers(context.Background(), l)
	if err != nil {
		return 0, err
	}
	if len(names) > 0 {
		return domain.ProcessSame, nil
	}
	return i.cfg.Inner.Inspect(l)
}

func (i *Inspector) Terminate(ctx context.Context, l domain.Launch) error {
	names, err := i.containers(ctx, l)
	if err != nil {
		return err
	}
	for _, name := range names {
		i.rt.control("kill", name)
		i.rt.control("rm", "--force", name)
	}
	if left, err := i.containers(ctx, l); err != nil {
		return err
	} else if len(left) > 0 {
		return fmt.Errorf("container %s is still running after %s was told to remove it", left[0], i.rt.Flavor)
	}
	return i.cfg.Inner.Terminate(ctx, l)
}

func (i *Inspector) containers(ctx context.Context, l domain.Launch) ([]string, error) {
	if !domain.ValidLaunch(l) {
		return nil, fmt.Errorf("process group %d is not one Zest could have started", l.PGID)
	}
	rt, err := i.runtime(ctx)
	if err != nil {
		return nil, fmt.Errorf("can't look for the command's container: %w", err)
	}
	out, err := rt.output(ctx, infoTimeout, "ps", "--filter", "label="+LabelGroup+"="+strconv.Itoa(l.PGID), "--format", "{{.Names}}")
	if err != nil {
		return nil, fmt.Errorf("can't look for the command's container: %w", err)
	}
	var names []string
	for name := range strings.FieldsSeq(out) {
		created, err := rt.output(ctx, infoTimeout, "inspect", "--format", "{{.Created}}", name)
		if err != nil {
			continue
		}
		at, ok := parseCreated(strings.TrimSpace(created))
		if !ok {
			return nil, fmt.Errorf("can't read when container %s was created: %q", name, clean(created))
		}
		if at.After(l.StartTime.Add(-createdBefore)) && at.Before(l.StartTime.Add(createdAfter)) {
			names = append(names, name)
		}
	}
	return names, nil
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
