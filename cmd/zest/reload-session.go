package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	"github.com/bezmoradi/zest/internal/adapters/tools/bash"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/services"
	sessionports "github.com/bezmoradi/zest/internal/core/session/ports"
)

var errJournalDeleted = conversation.OwnErrorf("this session's file was deleted, so it can't take changed settings; a new one from `/new` does")

func (s *uiSessions) Reload(ctx context.Context, want tui.KeptChoices) (tui.Session, error) {
	return s.reopenWith(ctx, want, forOpenSession)
}

func (s *uiSessions) Apply(ctx context.Context, want tui.KeptChoices) (tui.Session, error) {
	return s.reopenWith(ctx, want, forOwnChanges)
}

func (s *uiSessions) reopenWith(ctx context.Context, want tui.KeptChoices, why reading) (tui.Session, error) {
	s.mu.Lock()
	open, root, policy := s.open, s.root, s.policy
	s.mu.Unlock()
	live, err := open.runner.Live()
	if err != nil {
		return tui.Session{}, err
	}
	plan, err := s.reload.read(why)
	if err != nil {
		return tui.Session{}, err
	}
	defer s.startsFor(why)()
	before := s.inUse()
	s.reload.use(plan)
	defer s.setReloading(false)
	reloaded, err := s.reopen(ctx, plan, reopening{open: open, root: root, policy: policy, live: live, kept: want, shells: before.shells})
	if err != nil {
		s.mcp.discard(ctx)
		s.putBack(before)
		if kerr := processExtensions().Keep(s.ctx, before.extensions.active); kerr != nil {
			s.logger.Error(s.ctx, "releasing the extensions of a reload that failed", "error", kerr.Error())
		}
		return tui.Session{}, err
	}
	reloaded.Notices = append(reloaded.Notices, agentdomain.Notices(s.tuneProvider(plan, want.KeepEffort))...)
	plan.namesExtensionsBack(before.extensions.active, s.activeExtensions())
	s.settles(ctx, plan, why)
	reloaded.Notices = append(reloaded.Notices, agentdomain.Notices(s.rules.changed(ctx), ruleHints...)...)
	reloaded.Reloaded = &plan.out
	return reloaded, nil
}

type reopening struct {
	open   openSession
	root   string
	policy *services.Policy
	live   agentservices.Live
	kept   tui.KeptChoices
	shells map[string]shell
}

func (s *uiSessions) reopen(ctx context.Context, plan reloadPlan, r reopening) (tui.Session, error) {
	cfg := s.config()
	cfg.Model = r.live.Model
	if plan.out.Model != "" && !r.kept.KeepModel {
		cfg.Model = plan.out.Model
	}
	saved, err := s.store.Exists(r.open.id)
	if err != nil {
		return tui.Session{}, err
	}
	s.setReloading(true)
	if plan.changes(shellKey) {
		if err := s.replaceShell(ctx, cfg, r); err != nil {
			return tui.Session{}, err
		}
	}
	settings, notices := s.settingsFor(cfg, s.currentProvider(), r.root)
	if !plan.changes(configs.AutopilotKey) {
		settings.Autopilot, notices = autopilotIn(r.root, cfg, r.live.Autopilot)
	}
	if !plan.changes(configs.ReadOnlyKey) {
		settings.ReadOnly = r.live.ReadOnly
	}
	if !plan.changes(configs.BuilderKey) {
		settings.Builder = r.live.Builder
	}
	started, unsent, err := s.again(ctx, saved, settings, r)
	if err != nil {
		return tui.Session{}, err
	}
	settings.ExploreApprover = exploreApprover(r.root, cfg.Paths)
	settings.Asker, settings.Turns, settings.BuildsAside = s.asker, r.policy.Turns(), true
	runner, err := s.core.Runner(s.ctx, started, settings, denyFirst(s.allowlist, isolateApprover(s.isolateOptions, r.policy)))
	if err != nil {
		return tui.Session{}, err
	}
	live, err := runner.Live()
	if err != nil {
		return tui.Session{}, err
	}
	if err := ctx.Err(); err != nil {
		return tui.Session{}, err
	}
	if unsent {
		if err := s.lifecycle.Renew(started.Journal, started.Header, settings.Snapshot); err != nil {
			return tui.Session{}, err
		}
	}
	if err := s.switchRules(plan, runner, r); err != nil {
		return tui.Session{}, err
	}
	runner.TakeOver(r.open.runner)
	keeps := s.keepsFolders(r.root)
	s.usesReads()
	servers := s.settleReload(started, runner, r)
	shown := s.shown(started, settings, runner, r.policy, !unsent, !unsent, notices)
	shown.Servers = servers
	s.useItems(r.root)
	shown.Also = s.setup.opens(started, live, keeps)
	return shown, nil
}

func (s *uiSessions) startsFor(why reading) (done func()) {
	s.mcp.reads(why.own)
	s.setOwnOnly(why.own)
	return func() {
		s.setOwnOnly(false)
		s.mcp.readsNothing()
	}
}

func (s *uiSessions) settles(ctx context.Context, plan reloadPlan, why reading) {
	if why.own {
		s.setup.usesOwn(ctx, plan.fresh, plan.out.Theme)
		return
	}
	s.allowlist.own.reads(plan.fresh.User)
	s.setup.usesConfig(ctx, plan.fresh, plan.out.Theme)
}

func (s *uiSessions) again(ctx context.Context, saved bool, settings agentservices.SessionSettings, r reopening) (started agentservices.Session, unsent bool, err error) {
	opened := sessionports.Opened{Journal: r.open.journal}
	switch {
	case saved:
		if opened.Loaded, err = s.store.Read(r.open.id); err != nil {
			return agentservices.Session{}, false, err
		}
	case !s.lifecycle.Unsaved(r.open.journal):
		return agentservices.Session{}, false, errJournalDeleted
	case r.open.loaded != nil:
		opened.Loaded = *r.open.loaded
	default:
		started, err = s.core.Again(ctx, r.open.id, r.open.journal, r.root, settings)
		return started, true, err
	}
	started, err = s.core.Reload(ctx, opened, settings.Model)
	return started, false, err
}

func (s *uiSessions) replaceShell(ctx context.Context, cfg configs.Config, r reopening) error {
	fresh, err := newShell(ctx, cfg, r.root, s.kills, s.logger)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shells[r.root] = fresh.keepsShellsOf(r.shells[r.root])
	return nil
}

func (s *uiSessions) switchRules(plan reloadPlan, runner *agentservices.Runner, r reopening) error {
	rules := s.allowlist.rules()
	s.allowlist.replace(rulesOf(plan.fresh.User))
	r.policy.UseAutopilot(runner)
	r.policy.UseRecorder(runner)
	if !plan.recordsPolicy && runner.Autopilot() == r.live.Autopilot {
		return nil
	}
	if err := r.policy.Record(s.ctx, permission.TriggerReload); err != nil {
		s.allowlist.replace(rules)
		r.policy.UseAutopilot(r.open.runner)
		r.policy.UseRecorder(r.open.runner)
		return fmt.Errorf("the changed rules couldn't be recorded: %w", err)
	}
	return nil
}

func (s *uiSessions) settleReload(started agentservices.Session, runner *agentservices.Runner, r reopening) (servers string) {
	s.keepWatcher(r.root, started.Watch())
	s.mu.Lock()
	now, active, quiet := s.shells[r.root], s.extensions.active, quietNotices(s.cfg)
	s.open.runner = runner
	retired := s.retired
	s.retired = nil
	s.mu.Unlock()
	if now.watcher != nil {
		now.watcher.NoticeAfter(quiet)
	}
	for _, sh := range retired {
		if sh.background == now.background {
			now.startsShells()
			sh.releaseRunner()
			continue
		}
		sh.release()
	}
	servers = s.mcp.use(s.ctx)
	if err := processExtensions().Keep(s.ctx, active); err != nil {
		s.logger.Error(s.ctx, "releasing the extensions from before the reload failed", "error", err.Error())
	}
	s.logger.Info(s.ctx, "session reloaded", "session", started.Header.SessionID, "model", started.Info.Model)
	return servers
}

func (s *uiSessions) setReloading(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloading = on
}

func (s *uiSessions) keepWatcher(root string, watch agentports.ShellWatch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, ok := s.shells[root]
	if watcher, isOurs := watch.(*bash.Watcher); ok && isOurs {
		sh.watcher = watcher
		s.shells[root] = sh
	}
}

func (s *uiSessions) tuneProvider(plan reloadPlan, keepEffort bool) []string {
	s.mu.Lock()
	cfg, provider := s.cfg, s.provider
	s.mu.Unlock()
	err := provider.Retune(tuningOf(cfg))
	if !keepEffort && plan.changes(keyOfField("Effort", cfg.Provider)) {
		err = errors.Join(err, provider.SetEffort(cfg.Effort))
	}
	if err != nil {
		return []string{"some settings of the provider don't apply: " + err.Error()}
	}
	return nil
}
