package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	"github.com/bezmoradi/zest/internal/core/contracts"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/services"
)

var (
	appliedByReload     = agentdomain.SetupApplies{One: reloadApplies, Several: "`/reload` applies them"}
	appliedByNewServer  = agentdomain.SetupApplies{One: newServerApplies, Several: "to use them, " + thenNewServer}
	appliedByNewSession = agentdomain.SetupApplies{One: "a new session uses it", Several: "a new session uses them"}
)

var toldApart = []string{"permissions.", "tools", "hooks", extensionsPart, serversKey}

var reloadedParts = map[agentdomain.SetupKind]string{
	agentdomain.SetupSkill:        "Skills",
	agentdomain.SetupInstructions: "Instruction files",
	agentdomain.SetupAgent:        "Agents",
}

type setupView struct {
	fileApplies    agentdomain.SetupApplies
	foldersApplies agentdomain.SetupApplies
	screen         bool
	isolated       bool
	clean          bool
	fixed          []string
	kept           func(provider string) []string
	config         func() configs.Config
	tell           func(line string) error
}

type setupWatch struct {
	setupView
	sanitizer contracts.Sanitizer
	logger    contracts.Logger

	mu      sync.Mutex
	root    string
	folders agentdomain.SetupNews
	file    agentdomain.SetupNews
}

func newSetupWatch(ctx context.Context, started configs.Config, theme tui.Theme, view setupView, sanitizer contracts.Sanitizer, logger contracts.Logger) *setupWatch {
	w := &setupWatch{setupView: view, sanitizer: sanitizer, logger: logger}
	w.usesConfig(ctx, started, theme)
	return w
}

func (w *setupWatch) opens(started agentservices.Session, live agentservices.Live, keepsFolders bool) (changed []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.root = started.Header.Root
	parts := folderParts(started.Skills, live.Instructions, started.Agents)
	if keepsFolders {
		w.folders.UsesOwn(parts)
		return nil
	}
	for _, kind := range w.folders.Uses(parts) {
		changed = append(changed, reloadedParts[kind])
	}
	return changed
}

func (w *setupWatch) usesConfig(ctx context.Context, cfg configs.Config, theme tui.Theme) {
	w.takesOver(ctx, cfg, theme, func(parts []agentdomain.SetupPart) { w.file.Uses(parts) })
}

func (w *setupWatch) usesSettings(ctx context.Context, cfg configs.Config, theme tui.Theme) {
	w.takesOver(ctx, cfg, theme, w.file.UsesSettings)
}

func (w *setupWatch) usesOwn(ctx context.Context, cfg configs.Config, theme tui.Theme) {
	w.takesOver(ctx, cfg, theme, w.file.UsesOwn)
}

func (w *setupWatch) takesOver(ctx context.Context, cfg configs.Config, theme tui.Theme, use func([]agentdomain.SetupPart)) {
	parts, err := w.partsWith(cfg, themeContent(theme, nil))
	if err != nil {
		w.logger.Warn(ctx, "noting which settings this session uses failed", "error", err.Error())
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	use(parts)
}

func (w *setupWatch) writing(before, after configs.User) func(wrote bool) {
	w.mu.Lock()
	was, wasErr := w.partsOfUser(before)
	is, isErr := w.partsOfUser(after)
	return func(wrote bool) {
		defer w.mu.Unlock()
		if !wrote {
			return
		}
		if err := errors.Join(wasErr, isErr); err != nil {
			w.logger.Warn(context.Background(), "telling a saved choice from other changes failed", "error", err.Error())
			return
		}
		w.file.Saved(was, is)
	}
}

func keysOfFlags(model, effort, autopilot, readOnly bool) []string {
	var keys []string
	for _, flag := range []struct {
		given bool
		key   string
	}{{model, modelKey}, {effort, reloadKeys["Effort"].key}, {autopilot, configs.AutopilotKey}, {readOnly, configs.ReadOnlyKey}} {
		if flag.given {
			keys = append(keys, flag.key)
		}
	}
	return keys
}

func (w *setupWatch) tellsNews(ctx context.Context) {
	line := w.news(ctx)
	if line == "" {
		return
	}
	if err := w.tell(w.sanitizer.Reveal(instructions.Notice("%s", line))); err != nil {
		w.logger.Error(ctx, "showing what waits for a reload failed", "error", err.Error())
	}
}

func (w *setupWatch) news(ctx context.Context) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	changes := w.folders.Since(w.foldersNow(ctx))
	if parts, err := w.reloadable(); err != nil {
		w.logger.Warn(ctx, "checking whether the config file changed failed", "error", err.Error())
	} else {
		changes = append(changes, w.file.Since(parts)...)
	}
	return changes.Line(w.fileApplies, w.foldersApplies)
}

func (w *setupWatch) foldersNow(ctx context.Context) []agentdomain.SetupPart {
	cfg := w.config()
	block := sessionInstructions(cfg.Paths).Load(ctx, w.root, cfg.InstructionsMaxBytes).Block
	if w.clean {
		return agentdomain.InstructionParts(block)
	}
	return folderParts(skillList(findSkills(ctx, w.root, cfg, w.isolated), nil), block, agentList(findAgents(ctx, w.root, newInstructionRules(cfg.Paths))))
}

func folderParts(skills agentdomain.Skills, instructionBlock string, agents agentdomain.Agents) []agentdomain.SetupPart {
	return slices.Concat(skills.SetupParts(), agentdomain.InstructionParts(instructionBlock), agents.SetupParts())
}

func (w *setupWatch) reloadable() ([]agentdomain.SetupPart, error) {
	fresh, err := w.inFile()
	if err != nil {
		return nil, err
	}
	if _, err := checkReloadable(fresh, newThemeFiles(fresh.Paths).Load, w.config().Shell, w.root); err != nil {
		return nil, err
	}
	return w.partsOf(fresh)
}

func (w *setupWatch) partsOfUser(user configs.User) ([]agentdomain.SetupPart, error) {
	cfg, err := configs.Settle(configSources(w.config().Paths.File), user)
	if err != nil {
		return nil, err
	}
	if w.clean {
		cfg = cleanConfig(cfg)
	}
	return w.partsOf(cfg)
}

func (w *setupWatch) inFile() (configs.Config, error) {
	cfg, err := loadConfig(w.config().Paths.File)
	if err != nil {
		return configs.Config{}, err
	}
	if w.clean {
		cfg = cleanConfig(cfg)
	}
	return cfg, nil
}

func themeContent(theme tui.Theme, err error) string {
	return fmt.Sprintf("%#v %v", theme, err)
}

func (w *setupWatch) partsOf(cfg configs.Config) ([]agentdomain.SetupPart, error) {
	return w.partsWith(cfg, themeContent(loadTheme(newThemeFiles(cfg.Paths), cfg.Theme)))
}

func (w *setupWatch) partsWith(cfg configs.Config, theme string) ([]agentdomain.SetupPart, error) {
	inUse := w.config()
	same := sameService(inUse, cfg)
	ofProviderInUse := cfg
	if cfg.Provider != inUse.Provider {
		var err error
		if ofProviderInUse, err = cfg.WithProvider(configSources(cfg.Paths.File), inUse.Provider); err != nil {
			return nil, err
		}
	}
	ownKey := func(s configs.Setting) bool { return strings.HasPrefix(s.Key, providerKeysPrefix(inUse.Provider)) }
	isProviders := func(s configs.Setting) bool { return strings.HasPrefix(s.Key, providerPrefix) }
	settings := slices.Concat(
		slices.DeleteFunc(cfg.Settings(), isProviders),
		slices.DeleteFunc(ofProviderInUse.Settings(), func(s configs.Setting) bool { return !ownKey(s) }))
	parts := entryParts(cfg, w.isolated)
	kept := w.kept(inUse.Provider)
	for _, setting := range settings {
		part := agentdomain.SetupPart{
			Kind:    agentdomain.SetupSetting,
			Name:    setting.Key,
			Key:     setting.Key,
			Content: setting.Value,
			When:    settingTiming(setting.Key, inUse.Provider, same),
			State:   w.stateOf(setting.Key, inUse.Provider, kept),
		}
		if shown, ok := tui.SettingHelp(setting.Key, inUse.Provider); ok {
			part.Name = shown.Name
		} else if own, ok := ownKeyOfSetting(setting.Key); ok {
			part.Name = own.Name
		}
		if setting.Key == themeKey {
			part.Content = theme
		}
		parts = append(parts, part)
	}
	return parts, nil
}

func settingTiming(key, provider string, sameService bool) agentdomain.SetupTiming {
	if _, ownKey := ownKeyOfSetting(key); ownKey {
		return agentdomain.SetupAtOnce
	}
	if key == configs.ItemsKey {
		return agentdomain.SetupOnReload
	}
	for field, apart := range reloadedApart {
		switch {
		case apart != key:
		case field != "Model":
			return agentdomain.SetupAtOnce
		case sameService:
			return agentdomain.SetupWhenSaved
		}
	}
	for field, k := range reloadKeys {
		if keyOfField(field, provider) != key {
			continue
		}
		_, usedOnceSaved := savedKeys[field]
		switch when := k.timing(sameService); {
		case when == fromNextRequest:
			return agentdomain.SetupAtOnce
		case when == onReload && usedOnceSaved:
			return agentdomain.SetupWhenSaved
		case when == onReload:
			return agentdomain.SetupOnReload
		}
	}
	return agentdomain.SetupNotOnReload
}

func (w *setupWatch) stateOf(key, provider string, kept []string) agentdomain.SetupState {
	isKey := func(listed string) bool {
		return strings.Replace(listed, providerKeyPrefix, providerKeysPrefix(provider), 1) == key
	}
	switch {
	case slices.ContainsFunc(toldApart, func(start string) bool { return strings.HasPrefix(key, start) }):
		return agentdomain.SetupToldApart
	case slices.ContainsFunc(w.fixed, isKey):
		return agentdomain.SetupFixedByFlag
	case slices.Contains(kept, key):
		return agentdomain.SetupKeptForSession
	case !w.screen && strings.HasPrefix(key, "ui."), w.isolated && key == shellKey:
		return agentdomain.SetupLeftOutByMode
	}
	return agentdomain.SetupOn
}

func onOrOff(on bool) agentdomain.SetupState {
	if on {
		return agentdomain.SetupOn
	}
	return agentdomain.SetupOff
}

func entryParts(cfg configs.Config, isolated bool) []agentdomain.SetupPart {
	entry := func(kind agentdomain.SetupKind, name string, state agentdomain.SetupState, content any) agentdomain.SetupPart {
		return agentdomain.SetupPart{Kind: kind, Name: name, Content: fmt.Sprintf("%#v", content), When: agentdomain.SetupOnReload, State: state}
	}
	var parts []agentdomain.SetupPart
	for _, tool := range cfg.User.Tools {
		parts = append(parts, entry(agentdomain.SetupCommandTool, tool.Name, agentdomain.SetupOn, tool))
	}
	parts = append(parts, agentdomain.HookParts(hooksInUse(cfg))...)
	for _, extension := range cfg.User.Extensions {
		parts = append(parts, entry(agentdomain.SetupExtension, extension.Name, onOrOff(extension.Enabled), extension))
	}
	for _, server := range cfg.MCPServers {
		state := onOrOff(server.Enabled)
		if isolated {
			state = agentdomain.SetupLeftOutByMode
		}
		parts = append(parts, entry(agentdomain.SetupMCPServer, server.Name, state, server))
	}
	return parts
}
