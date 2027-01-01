package main

import (
	"context"
	"maps"
	"slices"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	keyports "github.com/bezmoradi/zest/internal/core/keys/ports"
)

const untilNewAfterFault = " for a `/new` after the fault is corrected; this session uses the one before"

func providerStillWaits(inUse, next string) string {
	if next == inUse {
		return "the changed API address or key source of " + providerLabel(next) + " waits" + untilNewAfterFault
	}
	return "the new provider waits" + untilNewAfterFault
}

type settingsInUse struct {
	cfg              configs.Config
	fileModel        knownModel
	shells           map[string]shell
	retired          []shell
	extensions       startedExtensions
	reloadExtensions bool
	auto             bool
	readOnly         bool
	provider         wiredProvider
	keys             keyports.KeyStore
	providerTables   map[string]map[string]any
	waiting          waitingProvider
	picked           providerWay
}

func (s *uiSessions) inUse() settingsInUse {
	s.mu.Lock()
	defer s.mu.Unlock()
	return settingsInUse{
		cfg:              s.cfg,
		fileModel:        s.reload.fileModel,
		shells:           maps.Clone(s.shells),
		retired:          slices.Clone(s.retired),
		extensions:       s.extensions,
		reloadExtensions: s.reloadExtensions,
		auto:             s.auto,
		readOnly:         s.readOnly,
		provider:         s.provider,
		keys:             s.keys,
		providerTables:   maps.Clone(s.providerTables),
		waiting:          s.waiting,
		picked:           s.picked,
	}
}

func (s *uiSessions) putBack(before settingsInUse) {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := slices.AppendSeq(slices.Clone(before.retired), maps.Values(before.shells))
	for _, sh := range s.shells {
		switch {
		case slices.ContainsFunc(known, func(k shell) bool { return k.runner == sh.runner }):
		case slices.ContainsFunc(known, func(k shell) bool { return k.background != nil && k.background == sh.background }):
			sh.releaseRunner()
		default:
			sh.release()
		}
	}
	before.cfg.OtherKeyEnvs = keyVariablesOfBoth(before.cfg, s.cfg)
	s.cfg, s.reload.fileModel = before.cfg, before.fileModel
	s.shells, s.retired = before.shells, before.retired
	s.nextReads = s.reads
	s.extensions, s.reloadExtensions = before.extensions, before.reloadExtensions
	s.auto, s.readOnly = before.auto, before.readOnly
	s.provider, s.keys, s.providerTables, s.picked = before.provider, before.keys, before.providerTables, before.picked
	s.waiting = before.waiting
}

func (s *uiSessions) New(ctx context.Context, want tui.NewSession) (tui.Session, error) {
	if err := ctx.Err(); err != nil {
		return tui.Session{}, err
	}
	why := newSessionReading(want.Own)
	plan, err := s.reload.read(why)
	if err != nil {
		return s.newAsBefore(ctx, want.Model, plan.nextProvider, err)
	}
	defer s.startsFor(why)()
	before := s.inUse()
	s.reload.use(plan)
	model := want.Model
	if plan.out.Model != "" && !want.KeepModel {
		model = plan.out.Model
	}
	sess, err := s.newOnWaitingProvider(ctx, model, want.KeepEffort, plan.fresh)
	if err == nil {
		s.allowlist.replace(rulesOf(plan.fresh.User))
		sess.Notices = append(sess.Notices, agentdomain.Notices(s.tuneProvider(plan, want.KeepEffort))...)
		plan.namesExtensionsBack(before.extensions.active, s.activeExtensions())
		s.settles(ctx, plan, why)
		sess.Notices = append(sess.Notices, agentdomain.Notices(s.rules.changed(ctx), ruleHints...)...)
		sess.Reloaded = &plan.out
		return sess, nil
	}
	s.putBack(before)
	if kerr := processExtensions().Keep(s.ctx, before.extensions.active); kerr != nil {
		s.logger.Error(s.ctx, "releasing the extensions of a session that didn't open failed", "error", kerr.Error())
	}
	if ctx.Err() != nil || !plan.changed {
		return tui.Session{}, err
	}
	sess, errBefore := s.newAsBefore(ctx, want.Model, plan.nextProvider, err)
	if errBefore != nil {
		s.logger.Error(s.ctx, "a new session couldn't open with the settings in use either", "error", errBefore.Error())
		return tui.Session{}, err
	}
	return sess, nil
}

func (s *uiSessions) newAsBefore(ctx context.Context, model, waiting string, fault error) (tui.Session, error) {
	sess, err := s.create(ctx, model)
	if err != nil {
		return tui.Session{}, err
	}
	sess.NotReloaded = fault
	if waiting != "" {
		sess.Notices = append(agentdomain.OwnNotices(providerStillWaits(s.config().Provider, waiting)), sess.Notices...)
	}
	return sess, nil
}
