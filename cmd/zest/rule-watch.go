package main

import (
	"context"
	"sync"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/knownrules/jsonfile"
	"github.com/bezmoradi/zest/internal/core/contracts"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	sinceLastSession = "changed since your last session"
	outsideSession   = "changed outside this session"
	reloadApplies    = "`/reload` applies it"
	newServerApplies = "to use it, " + thenNewServer
	allRulesInUI     = "`/permissions`"
	allRulesInShell  = "`zest permissions list`"
)

var ruleHints = []string{reloadApplies, "; see " + allRulesInUI}

type ruleWatch struct {
	known     permissionports.KnownRules
	file      string
	sanitizer contracts.Sanitizer
	logger    contracts.Logger

	mu       sync.Mutex
	sessions map[*sessionRules]bool
}

type sessionRules struct {
	ruleView
	watch *ruleWatch
	last  permission.Rules
	fault string
}

type ruleView struct {
	seeAll  string
	applies string
	inUse   func() permission.Rules
	tell    func(line string) error
}

func newRuleWatch(paths configs.Paths, sanitizer contracts.Sanitizer, logger contracts.Logger) *ruleWatch {
	return &ruleWatch{known: jsonfile.New(paths.State), file: paths.UserConfig(), sanitizer: sanitizer, logger: logger, sessions: map[*sessionRules]bool{}}
}

func (r userRules) named() permission.Rules {
	out := permission.Rules{Kinds: r.asks, Allow: r.list.Entries, Deny: r.deny.Entries, Ask: r.ask.Entries}
	for _, tool := range r.mcpTools {
		out.MCPTools = append(out.MCPTools, tool.Tool)
	}
	for _, tool := range r.extTools {
		out.ExtensionTools = append(out.ExtensionTools, tool.Tool)
	}
	return out
}

func (w *ruleWatch) inFile() (permission.Rules, error) {
	user, err := configs.LoadUser(w.file)
	if err != nil {
		return permission.Rules{}, err
	}
	return rulesOf(user).named(), nil
}

func (w *ruleWatch) opens(ctx context.Context, view ruleView) (*sessionRules, []string) {
	s := &sessionRules{ruleView: view, watch: w, last: view.inUse()}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sessions[s] = true
	now, err := w.inFile()
	if err != nil {
		return s, w.revealed(s.failed(ctx, err))
	}
	s.last = now
	var lines []string
	err = w.known.Update(ctx, w.file, func(known permission.Known) permission.Rules {
		lines = known.News(now, sinceLastSession, s.seeAll)
		return now
	})
	lines = append(lines, s.unused(s.inUse(), now)...)
	return s, w.revealed(append(lines, s.failed(ctx, err)...))
}

func (s *sessionRules) unused(inUse, file permission.Rules) []string {
	if s.applies == "" || inUse.ChangedTo(file).None() {
		return nil
	}
	return []string{s.applies}
}

func (s *sessionRules) changed(ctx context.Context) []string {
	w := s.watch
	w.mu.Lock()
	defer w.mu.Unlock()
	now, err := w.inFile()
	if err != nil {
		return w.revealed(s.failed(ctx, err))
	}
	changes := s.last.ChangedTo(now)
	if changes.None() {
		s.fault = ""
		return nil
	}
	lines := append(changes.Lines(outsideSession, s.seeAll), s.unused(s.inUse(), now)...)
	s.last = now
	err = w.known.Update(ctx, w.file, func(permission.Known) permission.Rules { return now })
	return w.revealed(append(lines, s.failed(ctx, err)...))
}

func (s *sessionRules) failed(ctx context.Context, err error) []string {
	if err == nil {
		s.fault = ""
		return nil
	}
	if s.fault == err.Error() {
		return nil
	}
	s.fault = err.Error()
	s.watch.logger.Warn(ctx, "checking whether the permission rules changed failed", "error", s.fault)
	return []string{"couldn't check fully whether your permission rules changed: " + s.fault}
}

func (s *sessionRules) closes() {
	s.watch.mu.Lock()
	defer s.watch.mu.Unlock()
	delete(s.watch.sessions, s)
}

func (w *ruleWatch) writing(before, after configs.User) func(wrote bool) {
	was, is := rulesOf(before).named(), rulesOf(after).named()
	if was.ChangedTo(is).None() {
		return func(bool) {}
	}
	w.mu.Lock()
	return func(wrote bool) {
		var news map[*sessionRules][]string
		if wrote {
			news = w.saved(was, is)
		}
		w.mu.Unlock()
		for s, lines := range news {
			s.tells(context.Background(), lines)
		}
	}
}

func (w *ruleWatch) saved(before, after permission.Rules) map[*sessionRules][]string {
	news := map[*sessionRules][]string{}
	for s := range w.sessions {
		if changes := s.last.ChangedTo(before); !changes.None() {
			inUse := takeOwnChange(s.inUse(), before, after)
			news[s] = w.revealed(append(changes.Lines(outsideSession, s.seeAll), s.unused(inUse, after)...))
		}
		s.last = after
	}
	if err := w.known.Update(context.Background(), w.file, func(permission.Known) permission.Rules { return after }); err != nil {
		w.logger.Warn(context.Background(), "noting a saved permission rule as known failed", "error", err.Error())
	}
	return news
}

func (s *sessionRules) tells(ctx context.Context, lines []string) {
	for _, line := range lines {
		if err := s.tell(line); err != nil {
			s.watch.logger.Error(ctx, "showing that the permission rules changed failed", "error", err.Error())
			return
		}
	}
}

func (w *ruleWatch) revealed(lines []string) []string {
	for i, line := range lines {
		lines[i] = w.sanitizer.Reveal(line)
	}
	return lines
}

type runChecks struct {
	deleted *deletedWatch
	rules   *sessionRules
	setup   *setupWatch
}

func (c runChecks) after(ctx context.Context, recorded bool) {
	c.deleted.check(ctx, recorded)
	ctx = context.WithoutCancel(ctx)
	c.rules.tells(ctx, c.rules.changed(ctx))
	c.setup.tellsNews(ctx)
}

func (s *sessionRules) printChanged(ctx context.Context) error {
	for _, line := range s.changed(context.WithoutCancel(ctx)) {
		if err := s.tell(line); err != nil {
			return err
		}
	}
	return nil
}
