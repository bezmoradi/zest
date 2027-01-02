package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/contain"
	"github.com/bezmoradi/zest/internal/adapters/extensions/wazero"
	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
	"github.com/bezmoradi/zest/internal/adapters/tools/toolbox"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	stateGuestFolder = "/state"
	copiesFolder     = "extensions"
	wasmSuffix       = ".wasm"
)

var fixedFilterSources = map[string]string{
	"bash":         agentdomain.SourceCommand,
	"shell_output": agentdomain.SourceBackground,
	"shell_stop":   agentdomain.SourceBackground,
	"read":         agentdomain.SourceRead,
	"search":       agentdomain.SourceSearch,
	"skill":        agentdomain.SourceSkill,
	"explore":      agentdomain.SourceExplore,
}

type extensionCheck struct {
	cfg     configs.Config
	root    string
	home    string
	install bool
	taken   *agentdomain.TakenNames
}

func newExtensionCheck(cfg configs.Config, root string, install bool) (extensionCheck, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return extensionCheck{}, fmt.Errorf("finding the home folder for the extensions' ~ grants: %w", err)
	}
	return extensionCheck{cfg: cfg, root: root, home: home, install: install, taken: &agentdomain.TakenNames{}}, nil
}

type extensionVerdict struct {
	refused    error
	notStarted string
	warnings   []string
}

func (c extensionCheck) verdict(entry configs.Extension, d agentdomain.ExtensionDescription) extensionVerdict {
	var v extensionVerdict
	refuse := func(format string, args ...any) extensionVerdict {
		v.refused = agentdomain.RefuseExtension(entry.Name, format, args...)
		return v
	}
	for _, kind := range entry.Use.Kinds() {
		if !d.Declares(kind) {
			return refuse("is set up for %s, which it doesn't declare; it declares %s", kind, strings.Join(d.Kinds, ", "))
		}
	}
	for _, tool := range entry.Use.FilterTools {
		source, known := c.filterSource(tool)
		if tool == toolbox.Name {
			return refuse("output_filter names the tool %s, which no filter source covers: a call through the toolbox is filtered under the MCP tool's own name, <server>__<tool>", tool)
		}
		if !known {
			return refuse("output_filter names the tool %s, which no filter source covers", tool)
		}
		if !slices.Contains(d.Sources, source) {
			return refuse("output_filter names the tool %s, of the source %s, which it doesn't declare; it declares %s", tool, source, strings.Join(d.Sources, ", "))
		}
	}
	for _, tool := range entry.Use.ViewTools {
		source, known := c.filterSource(tool)
		switch {
		case agentdomain.ViewedSource(source), c.extensionTool(entry, tool):
		case tool == toolbox.Name:
			return refuse("view names the tool %s: name the MCP tool itself, <server>__<tool>", tool)
		case known, slices.Contains(ownToolNames(), tool), slices.Contains(configs.WebToolNames(), tool):
			return refuse("view names the tool %s, whose results only Zest draws; it can draw those of bash, read, search, command tools, MCP tools and tools of extensions", tool)
		default:
			return refuse("view names the tool %s, which isn't a tool there is", tool)
		}
	}
	if has, brings := namesOf(entry.Use), namesOf(withNames(entry.Use, d)); !has.Same(brings) {
		return refuse("brings %s, and its entry names %s. Run `zest extension pin %s` to review it", brings, has, entry.Name)
	}
	if !c.install {
		if missing := permission.UngrantedDoors(d.Doors, entry.Grants); len(missing) > 0 {
			return refuse("asks for the door `%s`, which isn't granted. Run `zest extension pin %s` to review it", missing[0], entry.Name)
		}
		for _, g := range permission.UngrantedDoors(entry.Grants, d.Doors) {
			v.warnings = append(v.warnings, fmt.Sprintf("extension %s: grants %s, which its module doesn't declare, so the extension doesn't get it", entry.Name, g))
		}
	}
	if problem := agentdomain.WithheldVariable(d.Doors, keyVariables(c.cfg)); problem != "" {
		return refuse("%s", problem)
	}
	problem, rootDependent := c.folderProblem(d.Doors)
	switch {
	case problem == "":
	case rootDependent:
		v.notStarted = problem
	default:
		return refuse("%s", problem)
	}
	return v
}

func (c extensionCheck) extensionTool(entry configs.Extension, tool string) bool {
	return slices.ContainsFunc(append([]configs.Extension{entry}, c.cfg.User.Extensions...), func(e configs.Extension) bool {
		own, named := strings.CutPrefix(tool, permission.ExtensionToolPrefix+e.Name+"__")
		return named && own != ""
	})
}

func (c extensionCheck) filterSource(tool string) (string, bool) {
	if source, ok := fixedFilterSources[tool]; ok {
		return source, true
	}
	if slices.ContainsFunc(c.cfg.User.Tools, func(t configs.Tool) bool { return t.Name == tool }) {
		return agentdomain.SourceCommand, true
	}
	if slices.ContainsFunc(c.cfg.MCPServers, func(s configs.MCPServer) bool { return strings.HasPrefix(tool, s.Name+mcp.Separator) }) {
		return agentdomain.SourceMCP, true
	}
	return "", false
}

func (c extensionCheck) folders(doors []permission.Door) []permission.GrantedFolder {
	var out []permission.GrantedFolder
	for _, g := range doors {
		if !g.Files() {
			continue
		}
		if g.Target == permission.ProjectFolder && c.root == "" {
			out = append(out, permission.GrantedFolder{Door: g, Path: permission.ProjectFolder})
			continue
		}
		out = append(out, permission.GrantedFolder{Door: g, Path: contain.RealOrGiven(c.grantPath(g)), FromRoot: g.Target == permission.ProjectFolder})
	}
	return out
}

func (c extensionCheck) folderProblem(doors []permission.Door) (string, bool) {
	var hidden []permission.HiddenFolder
	for _, name := range hiddenFolders(c.cfg.Paths) {
		hidden = append(hidden, permission.HiddenFolder{Name: name, Path: contain.RealOrGiven(name)})
	}
	fault, found := permission.FolderFault(doors, c.folders(doors), hidden, stateGuestFolder, func(path, folder string) bool {
		_, inside := contain.Respelled(path, []string{folder})
		return inside
	})
	if !found {
		return "", false
	}
	return c.where(fault.FromRoot, fault.Problem), fault.FromRoot
}

func hiddenFolders(paths configs.Paths) []string {
	return slices.Concat(zestFolders(paths), []string{filepath.Dir(paths.UserConfig())}, permission.SystemFolders())
}

func (c extensionCheck) where(fromRoot bool, problem string) string {
	if !fromRoot {
		return problem
	}
	return problem + fmt.Sprintf(", in a session rooted at %s", c.root)
}

func (c extensionCheck) holds(doors []permission.Door, isolated bool) *permission.ExtensionHolds {
	h := &permission.ExtensionHolds{}
	realRoot, rootErr := filepath.EvalSymlinks(c.root)
	for _, g := range doors {
		if g.Files() && isolated && g.Target != permission.ProjectFolder {
			continue
		}
		h.Doors = append(h.Doors, g)
		if !g.Files() || g.Target == permission.ProjectFolder {
			continue
		}
		real, err := filepath.EvalSymlinks(c.grantPath(g))
		if rootErr != nil || err != nil || !contain.Within(realRoot, real) {
			h.Outside = append(h.Outside, g.String())
		}
	}
	return h
}

func (c extensionCheck) grantPath(g permission.Door) string {
	switch {
	case g.Target == permission.ProjectFolder:
		return c.root
	case g.Target == "~" || strings.HasPrefix(g.Target, "~/"):
		return filepath.Join(c.home, strings.TrimPrefix(g.Target, "~"))
	}
	return g.Target
}

var processExtensionLoader = sync.OnceValue(func() *wazero.Loader { return wazero.New(configs.Proxy, wire.NameProxy, contain.Disk{}) })

var processExtensions = sync.OnceValue(func() *wazero.Session { return processExtensionLoader().NewSession() })

type startedExtensions struct {
	notices     []string
	unavailable error
	active      []agentdomain.ActiveExtension
	offered     []offeredTools
}

type offeredTools struct {
	extension agentdomain.ActiveExtension
	holds     *permission.ExtensionHolds
	tools     []agentdomain.ExtensionTool
}

func (s startedExtensions) register(registry agentports.ToolRegistry, keys func() []string, sanitizer contracts.Sanitizer) error {
	for _, o := range s.offered {
		for _, t := range o.tools {
			if err := registry.Register(&extensionTool{session: processExtensions(), ext: o.extension, holds: o.holds, tool: t, keys: keys, sanitizer: sanitizer}); err != nil {
				return fmt.Errorf("offering the tool %s of the extension %s: %w", t.Name, o.extension.Name, err)
			}
		}
	}
	return nil
}

func activeExtension(check extensionCheck, entry configs.Extension, loaded agentdomain.LoadedExtension, unavailable string, isolated bool) agentdomain.ActiveExtension {
	active := agentdomain.ActiveExtension{Name: entry.Name, SHA256: entry.SHA256, CheckTools: entry.Use.CheckTools, EditCheck: entry.Use.EditCheck, MaxInputBytes: loaded.Description.Resources.MaxInputBytes, Unavailable: unavailable}
	if entry.Use.Filter {
		active.FilterTools = entry.Use.FilterTools
	}
	if !entry.Use.Check {
		active.CheckTools = nil
	}
	active.Commands, active.Sign = describedCommands(entry.Use, loaded.Description), entry.Use.Sign
	if unavailable != "" {
		return active
	}
	active.ViewTools, active.Answers = entry.Use.ViewTools, entry.Use.Answer
	if entry.Use.Panel {
		active.Items = loaded.Description.Items
	}
	active.Doors = loaded.Description.Doors
	for _, d := range active.Doors {
		if d.Files() && (!isolated || d.Target == permission.ProjectFolder) {
			path := check.grantPath(d)
			active.Folders = append(active.Folders, agentdomain.GrantFolder{Door: d, Path: path, Mount: path})
		}
		if d.Kind == permission.DoorState {
			active.Folders = append(active.Folders, agentdomain.GrantFolder{Door: d, Path: check.cfg.Paths.ExtensionState(entry.Name), Mount: stateGuestFolder})
		}
		if value, set := os.LookupEnv(d.Target); d.Kind == permission.DoorEnv && set {
			active.Env = append(active.Env, agentdomain.EnvValue{Name: d.Target, Value: value})
		}
	}
	return active
}

func loadExtensions(ctx context.Context, loader agentports.ExtensionLoader, cfg configs.Config, root string, isolated bool) (startedExtensions, error) {
	var started startedExtensions
	check, err := newExtensionCheck(cfg, root, false)
	if err != nil {
		return started, err
	}
	for _, entry := range cfg.User.Extensions {
		if !entry.Enabled {
			continue
		}
		if err := check.takeNames(entry); err != nil {
			return started, &refusedExtension{name: entry.Name, problem: err, configFile: cfg.Paths.File}
		}
		loaded, err := loader.Load(ctx, entry.Name, entry.Module, entry.SHA256)
		if failed, ok := errors.AsType[*agentdomain.ExtensionError](err); ok && failed.Failure == agentdomain.ExtensionNotStarted {
			started.notStarted(entry.Name, failed.Problem)
			started.active = append(started.active, activeExtension(check, entry, loaded, failed.Problem, isolated))
			continue
		}
		if err != nil {
			return started, &refusedExtension{name: entry.Name, problem: err, configFile: cfg.Paths.File}
		}
		v := check.verdict(entry, loaded.Description)
		if v.refused != nil {
			return started, &refusedExtension{name: entry.Name, problem: v.refused, configFile: cfg.Paths.File}
		}
		started.notices = append(started.notices, v.warnings...)
		if v.notStarted != "" {
			started.notStarted(entry.Name, v.notStarted)
		}
		active := activeExtension(check, entry, loaded, v.notStarted, isolated)
		started.active = append(started.active, active)
		if entry.Use.Tool && v.notStarted == "" {
			started.offered = append(started.offered, offeredTools{extension: active, holds: check.holds(loaded.Description.Doors, isolated), tools: loaded.Description.Tools})
		}
	}
	return started, nil
}

type refusedExtension struct {
	name       string
	problem    error
	configFile string
	noClean    bool
}

func (e *refusedExtension) Error() string {
	return e.problem.Error() + e.wayOn()
}

func (e *refusedExtension) OwnWords() []string { return []string{e.wayOn()} }

func (e *refusedExtension) wayOn() string {
	text := fmt.Sprintf(". To start without it, run `zest extension off %s`", e.name)
	if !e.noClean {
		text += ", or start once with `--clean`"
	}
	if e.configFile != "" {
		text += fmt.Sprintf(". It is set up in the file `--config` names, so add `%s` to a `zest extension` command", execution.CommandLine([]string{"--config", e.configFile}))
	}
	return text
}

func (e *refusedExtension) Unwrap() error {
	return e.problem
}

func (s *startedExtensions) openFolders(cfg configs.Config, root string, isolated bool) error {
	session := processExtensions()
	if err := session.HideFolders(hiddenFolders(cfg.Paths)); err != nil {
		return fmt.Errorf("finding the folders no extension may reach: %w", err)
	}
	for i, e := range s.active {
		if e.Unavailable != "" {
			continue
		}
		err := makeStateFolders(e)
		if err == nil {
			err = session.OpenFolders(e, root, isolated)
		}
		if err != nil {
			problem := "couldn't open a granted folder: " + err.Error()
			s.notStarted(e.Name, problem)
			s.active[i].Unavailable = problem
			s.offered = slices.DeleteFunc(s.offered, func(o offeredTools) bool { return o.extension.Name == e.Name })
		}
	}
	return nil
}

func makeStateFolders(e agentdomain.ActiveExtension) error {
	for _, f := range e.Folders {
		if f.Door.Kind != permission.DoorState {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
			return fmt.Errorf("making the folder of state: %w", err)
		}
		if err := os.Mkdir(f.Path, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("making the folder of state: %w", err)
		}
	}
	return nil
}

func (s *startedExtensions) notStarted(name, problem string) {
	s.notices = append(s.notices, fmt.Sprintf("extension %s is unavailable for this session: it %s", name, problem))
	if s.unavailable == nil {
		s.unavailable = fmt.Errorf("extension %s can't start: it %s", name, problem)
	}
}
