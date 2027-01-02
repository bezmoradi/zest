package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/screen/domain"
	"github.com/bezmoradi/zest/internal/core/screen/ports"
)

const (
	viewLimit   = 200 * time.Millisecond
	viewWait    = time.Second
	drawnAtOnce = 2
	typedAtOnce = 2
)

var (
	errStopped = errors.New("it was stopped, because the session or its setup changed")
	errNoTurn  = errors.New("others kept it waiting for its turn")
)

type Drawer struct {
	Name      string
	Same      string
	Tools     []string
	MostBytes int
	Results   ports.ResultDrawer
	Answers   ports.AnswerDrawer
	Commands  []domain.OtherCommand
	Screens   ports.CommandScreens
	Sign      string
	Words     ports.Suggester
}

func (d Drawer) kind() domain.OtherKind {
	switch {
	case d.Results != nil:
		return domain.OtherView
	case d.Screens != nil:
		return domain.OtherCommands
	case d.Words != nil:
		return domain.OtherCompletions
	}
	return domain.OtherAnswer
}

type Drawers struct {
	clean    func(string) string
	panicked func()
	standard domain.Drawing
	places   chan struct{}
	typed    chan struct{}
	runs     sync.WaitGroup

	mu      sync.Mutex
	closed  bool
	drawers []*drawer
	notices []string
}

type drawer struct {
	Drawer
	ctx       context.Context
	stop      context.CancelFunc
	suggested time.Time
	tally
}

func NewDrawers(standard domain.Drawing, clean func(string) string, panicked func()) *Drawers {
	return &Drawers{standard: standard, clean: clean, panicked: panicked, places: make(chan struct{}, drawnAtOnce), typed: make(chan struct{}, typedAtOnce)}
}

func (d *Drawers) Use(ctx context.Context, drawers []Drawer, keepsState bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	before := d.drawers
	d.drawers = make([]*drawer, 0, len(drawers))
	for _, given := range drawers {
		at := slices.IndexFunc(before, func(b *drawer) bool {
			return keepsState && b.Name == given.Name && b.kind() == given.kind() && b.Same == given.Same
		})
		if at >= 0 {
			d.drawers = append(d.drawers, before[at])
			continue
		}
		own, stop := context.WithCancel(ctx)
		d.drawers = append(d.drawers, &drawer{Drawer: given, ctx: own, stop: stop})
	}
	for _, b := range before {
		if !slices.Contains(d.drawers, b) {
			b.stop()
		}
	}
}

func (d *Drawers) Close() {
	d.mu.Lock()
	d.closed = true
	for _, b := range d.drawers {
		b.stop()
	}
	d.mu.Unlock()
	d.runs.Wait()
}

func (d *Drawers) Draws(tool string) bool {
	return d.first(func(b *drawer) bool { return b.draws(tool) }) != nil
}

func (b *drawer) draws(tool string) bool {
	return b.Results != nil && slices.Contains(b.Tools, tool)
}

func (d *Drawers) first(wanted func(*drawer) bool) *drawer {
	d.mu.Lock()
	defer d.mu.Unlock()
	b := d.named(wanted)
	if b == nil || b.stopped() {
		return nil
	}
	return b
}

func (d *Drawers) named(wanted func(*drawer) bool) *drawer {
	at := slices.IndexFunc(d.drawers, wanted)
	if d.closed || at < 0 {
		return nil
	}
	return d.drawers[at]
}

func (d *Drawers) View(v domain.Viewed) []domain.Record {
	b := d.first(func(b *drawer) bool { return b.draws(v.Tool) })
	if b == nil || len(v.Input)+len(v.Text) > b.MostBytes {
		return nil
	}
	reply, err := ask(b.ctx, d, b, turn{places: d.places, limit: viewLimit, wait: viewWait}, func(ctx context.Context) (domain.ViewReply, int, error) {
		v.Input, v.Text = d.clean(v.Input), d.clean(v.Text)
		reply, err := b.Results.View(ctx, v)
		if err == nil {
			d.cleanRecords(reply.Records)
			err = domain.CheckView(reply.Records)
		}
		return reply, reply.NetworkUses, err
	})
	if err != nil || len(reply.Records) == 0 {
		return nil
	}
	return reply.Records
}

func (d *Drawers) cleanRecords(records []domain.Record) {
	for at := range records {
		records[at].Name = d.clean(records[at].Name)
		for _, values := range [][]domain.Value{records[at].Values, records[at].Text} {
			for v := range values {
				values[v].Text = d.clean(values[v].Text)
			}
		}
	}
}

func (d *Drawers) Look(q domain.LookQuestion) domain.AnswerLook {
	b := d.first(func(b *drawer) bool { return b.Answers != nil })
	if b == nil {
		return domain.AnswerLook{}
	}
	reply, err := ask(b.ctx, d, b, turn{places: d.places, limit: timeLimit, wait: timeLimit + viewWait}, func(ctx context.Context) (domain.LookReply, int, error) {
		reply, err := b.Answers.Look(ctx, q)
		if err == nil {
			err = domain.CheckAnswerLook(d.standard, reply.Look)
		}
		return reply, reply.NetworkUses, err
	})
	if err != nil {
		return domain.AnswerLook{}
	}
	return reply.Look
}

type ended[R any] struct {
	reply R
	err   error
}

type turn struct {
	places chan struct{}
	limit  time.Duration
	wait   time.Duration
}

func ask[R any](ctx context.Context, d *Drawers, b *drawer, t turn, run func(context.Context) (R, int, error)) (R, error) {
	var none R
	whole, done := context.WithTimeout(b.ctx, t.wait)
	defer done()
	defer context.AfterFunc(ctx, done)()
	began, answered := make(chan context.Context, 1), make(chan ended[R], 1)
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return none, errStopped
	}
	d.runs.Go(func() {
		defer d.panicked()
		select {
		case t.places <- struct{}{}:
		case <-whole.Done():
			return
		}
		defer func() { <-t.places }()
		own, stop := context.WithTimeout(whole, t.limit)
		defer stop()
		d.mu.Lock()
		b.asked++
		d.mu.Unlock()
		began <- own
		reply, networkUses, err := run(own)
		d.mu.Lock()
		b.networkUses += networkUses
		d.mu.Unlock()
		answered <- ended[R]{reply, err}
	})
	d.mu.Unlock()
	var own context.Context
	select {
	case own = <-began:
	case <-whole.Done():
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.closed || b.ctx.Err() != nil || ctx.Err() != nil {
			return none, errStopped
		}
		return none, errNoTurn
	}
	var got ended[R]
	select {
	case got = <-answered:
	case <-own.Done():
		select {
		case got = <-answered:
		default:
			got.err = own.Err()
		}
	}
	if got.err != nil && errors.Is(own.Err(), context.DeadlineExceeded) {
		if cutShort(own, whole) {
			return none, errNoTurn
		}
		got.err = fmt.Errorf("it took longer than %s", t.limit)
	}
	why := ""
	if got.err != nil {
		why = d.clean(got.err.Error())
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || b.ctx.Err() != nil || ctx.Err() != nil {
		return none, errStopped
	}
	if b.ended(why) && b.Screens == nil {
		d.say(b)
	}
	if why != "" {
		return none, errors.New(why)
	}
	return got.reply, nil
}

func cutShort(own, whole context.Context) bool {
	ends, _ := own.Deadline()
	last, _ := whole.Deadline()
	return ends.Equal(last)
}

func (d *Drawers) say(b *drawer) {
	what, instead := "the view of a result", "Zest shows its own look instead"
	switch b.kind() {
	case domain.OtherAnswer:
		what = "the look of answers"
	case domain.OtherCompletions:
		what, instead = "the completions after "+b.Sign, "Zest shows none instead"
	}
	d.notices = append(d.notices, fmt.Sprintf("%s by the extension %s failed: %s. %s; %d failures in a row stop it until `/reload`, and `/extensions` shows why", what, b.Name, b.why, instead, failuresToStop))
}

func (d *Drawers) Notices() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	notices := d.notices
	d.notices = nil
	return notices
}

func (d *Drawers) Runs() []domain.OtherRuns {
	d.mu.Lock()
	defer d.mu.Unlock()
	runs := make([]domain.OtherRuns, 0, len(d.drawers))
	for _, b := range d.drawers {
		runs = append(runs, b.runs(b.Name, b.kind()))
	}
	return runs
}
