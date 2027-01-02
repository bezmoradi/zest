package services

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/core/screen/domain"
	"github.com/bezmoradi/zest/internal/core/screen/ports"
)

const (
	timeLimit     = 5 * time.Second
	askedAtMost   = 300 * time.Millisecond
	runningAtOnce = 4
)

var errLate = fmt.Errorf("it took longer than %s", timeLimit)

type Source struct {
	Name   string
	Script bool
	Items  []string
	Same   string
	Off    bool
	Asks   ports.ItemSource
}

type Hooks struct {
	Clean   func(string) string
	Changed func()
	Panic   func()
}

type Items struct {
	hooks  Hooks
	places chan struct{}
	runs   sync.WaitGroup

	mu       sync.Mutex
	closed   bool
	sources  []*source
	off      []string
	question domain.Question
	number   int
	notices  []string
}

type source struct {
	Source
	ctx     context.Context
	stop    context.CancelFunc
	texts   map[string]domain.ShortText
	running bool
	started time.Time
	tally
}

func NewItems(hooks Hooks) *Items {
	return &Items{hooks: hooks, places: make(chan struct{}, runningAtOnce)}
}

func (i *Items) Use(ctx context.Context, sources []Source, keepsState bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.closed {
		return
	}
	before := i.sources
	i.sources, i.off = make([]*source, 0, len(sources)), nil
	for _, given := range sources {
		if given.Off {
			i.off = append(i.off, given.Items...)
			continue
		}
		at := slices.IndexFunc(before, func(s *source) bool { return keepsState && s.Name == given.Name && s.Same == given.Same })
		if at >= 0 {
			i.sources = append(i.sources, before[at])
			continue
		}
		own, stop := context.WithCancel(ctx)
		i.sources = append(i.sources, &source{Source: given, ctx: own, stop: stop})
	}
	for _, s := range before {
		if !slices.Contains(i.sources, s) {
			s.stop()
		}
	}
}

func (i *Items) Close() {
	i.mu.Lock()
	i.closed = true
	for _, s := range i.sources {
		s.stop()
	}
	i.mu.Unlock()
	i.runs.Wait()
}

func (i *Items) Names() []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	var names []string
	for _, s := range i.sources {
		names = append(names, s.Items...)
	}
	return names
}

func (i *Items) Off() []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return slices.Clone(i.off)
}

func (i *Items) Ask(q domain.Question) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.closed || len(i.sources) == 0 {
		return
	}
	i.question = q
	i.number++
	for _, s := range i.sources {
		i.start(s)
	}
}

func (i *Items) start(s *source) {
	if s.running || s.stopped() || s.ctx.Err() != nil {
		return
	}
	s.running = true
	wait := time.Until(s.started.Add(askedAtMost))
	i.runs.Go(func() {
		defer i.hooks.Panic()
		i.run(s, wait)
	})
}

func (i *Items) run(s *source, wait time.Duration) {
	select {
	case <-time.After(wait):
	case <-s.ctx.Done():
		return
	}
	select {
	case i.places <- struct{}{}:
	case <-s.ctx.Done():
		return
	}
	defer func() { <-i.places }()
	i.mu.Lock()
	number, question := i.number, i.question
	s.asked++
	s.started = time.Now()
	i.mu.Unlock()
	ctx, done := context.WithTimeout(s.ctx, timeLimit)
	defer done()
	onTime := context.AfterFunc(ctx, func() {
		defer i.hooks.Panic()
		i.late(ctx, s)
	})
	reply, err := s.Asks.Ask(ctx, question)
	onTime()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = errLate
	}
	var texts map[string]domain.ShortText
	if err == nil {
		texts, err = i.cleaned(s, reply)
	}
	why := ""
	if err != nil {
		why = i.hooks.Clean(err.Error())
	}
	i.take(s, number, reply.NetworkUses, texts, why)
}

func (i *Items) late(ctx context.Context, s *source) {
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return
	}
	i.mu.Lock()
	s.texts = nil
	i.mu.Unlock()
	i.hooks.Changed()
}

func (i *Items) cleaned(s *source, reply domain.Reply) (map[string]domain.ShortText, error) {
	for at, given := range reply.Texts {
		forms := slices.Clone(given.Text.Forms)
		for f := range forms {
			forms[f].Text = i.hooks.Clean(forms[f].Text)
		}
		reply.Texts[at].Text.Forms = forms
	}
	return reply.Checked(s.Items)
}

func (i *Items) take(s *source, number, networkUses int, texts map[string]domain.ShortText, why string) {
	i.mu.Lock()
	s.running = false
	if i.closed || s.ctx.Err() != nil {
		i.mu.Unlock()
		return
	}
	s.networkUses += networkUses
	s.texts = texts
	if s.ended(why) {
		i.say(s)
	}
	if number != i.number {
		i.start(s)
	}
	i.mu.Unlock()
	i.hooks.Changed()
}

func (i *Items) say(s *source) {
	which, left := "the item "+s.Name, "Its place is"
	if !s.Script {
		which, left = "the panel of the extension "+s.Name, "Its places are"
	}
	i.notices = append(i.notices, fmt.Sprintf("%s beside the input failed: %s. %s empty; %d failures in a row stop it until `/reload`, and `/extensions` shows why", which, s.why, left, failuresToStop))
}

func (i *Items) Notices() []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	notices := i.notices
	i.notices = nil
	return notices
}

func (i *Items) Texts() map[string]domain.ShortText {
	i.mu.Lock()
	defer i.mu.Unlock()
	texts := map[string]domain.ShortText{}
	for _, s := range i.sources {
		maps.Copy(texts, s.texts)
	}
	return texts
}

func (i *Items) Runs() []domain.OtherRuns {
	i.mu.Lock()
	defer i.mu.Unlock()
	runs := make([]domain.OtherRuns, 0, len(i.sources))
	for _, s := range i.sources {
		kind := domain.OtherPanel
		if s.Script {
			kind = domain.OtherScript
		}
		runs = append(runs, s.runs(s.Name, kind))
	}
	return runs
}
