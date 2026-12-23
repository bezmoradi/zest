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
	zestEnvPrefix    = "ZEST_"
	copiesFolder     = "extensions"
	wasmSuffix       = ".wasm"
)

var hiddenSystemFolders = []string{"/proc", "/sys", "/dev"}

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
}

func newExtensionCheck(cfg configs.Config, root string, install bool) (extensionCheck, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return extensionCheck{}, fmt.Errorf("finding the home folder for the extensions' ~ grants: %w", err)
	}
	return extensionCheck{cfg: cfg, root: root, home: home, install: install}, nil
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
	grants := d.Doors
	if !c.install {
		if missing := permission.UngrantedDoors(d.Doors, entry.Grants); len(missing) > 0 {
			return refuse("asks for the door `%s`, which isn't granted. Run zest extension pin %s to review it", missing[0], entry.Name)
		}
		for _, g := range permission.UngrantedDoors(entry.Grants, d.Doors) {
			v.warnings = append(v.warnings, fmt.Sprintf("extension %s: grants %s, which it no longer declares", entry.Name, g))
		}
		grants = entry.Grants
	}
	if problem := c.envProblem(grants); problem != "" {
		return refuse("%s", problem)
	}
	problem, rootDependent := c.folderProblem(grants)
	switch {
	case problem == "":
	case rootDependent:
		v.notStarted = problem
	default:
		return refuse("%s", problem)
	}
	return v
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

func (c extensionCheck) envProblem(grants []permission.Door) string {
	refused := keyVariables(c.cfg)
	for _, g := range grants {
		if g.Kind != permission.DoorEnv {
			continue
		}
		if slices.Contains(refused, g.Target) || strings.HasPrefix(g.Target, zestEnvPrefix) || otelHeaders(g.Target) {
			return fmt.Sprintf("grants %s, a variable Zest keeps from every program it starts", g)
		}
	}
	return ""
}

func otelHeaders(name string) bool {
	return strings.HasPrefix(name, "OTEL_EXPORTER_OTLP_") && strings.HasSuffix(name, "HEADERS")
}

type grantFolder struct {
	door     permission.Door
	path     string
	fromRoot bool
}

func (c extensionCheck) folders(grants []permission.Door) []grantFolder {
	var out []grantFolder
	for _, g := range grants {
		if !g.Files() {
			continue
		}
		if g.Target == permission.ProjectFolder && c.root == "" {
			out = append(out, grantFolder{door: g, path: permission.ProjectFolder})
			continue
		}
		folder := grantFolder{door: g, path: c.grantPath(g), fromRoot: g.Target == permission.ProjectFolder}
		if real, ok := contain.RealPath(folder.path); ok {
			folder.path = real
		}
		out = append(out, folder)
	}
	return out
}

func (c extensionCheck) folderProblem(grants []permission.Door) (string, bool) {
	folders := c.folders(grants)
	own := slices.Concat(zestFolders(c.cfg.Paths), []string{filepath.Dir(c.cfg.Paths.UserConfig())}, hiddenSystemFolders)
	state := slices.ContainsFunc(grants, func(d permission.Door) bool { return d.Kind == permission.DoorState })
	for _, f := range folders {
		if i := slices.IndexFunc(own, func(dir string) bool { return contain.Within(realOr(dir), f.path) }); i >= 0 {
			return c.where(f.fromRoot, fmt.Sprintf("grants %s, which is or lies inside %s, a folder no extension may reach", f.door, own[i])), f.fromRoot
		}
		if state && (f.path == "/" || contain.Within(stateGuestFolder, f.path)) {
			return c.where(f.fromRoot, fmt.Sprintf("grants %s with state, but its folder would collide with the state folder at %s", f.door, stateGuestFolder)), f.fromRoot
		}
	}
	for i, a := range folders {
		for _, b := range folders[i+1:] {
			if contain.Within(a.path, b.path) || contain.Within(b.path, a.path) {
				fromRoot := a.fromRoot != b.fromRoot
				return c.where(fromRoot, fmt.Sprintf("grants %s and %s, which overlap: declare one (files.write also reads)", a.door, b.door)), fromRoot
			}
		}
	}
	return "", false
}

func (c extensionCheck) where(fromRoot bool, problem string) string {
	if !fromRoot {
		return problem
	}
	return problem + fmt.Sprintf(", in a session rooted at %s", c.root)
}

func (c extensionCheck) holds(grants []permission.Door, isolated bool) *permission.ExtensionHolds {
	h := &permission.ExtensionHolds{}
	realRoot, rootErr := filepath.EvalSymlinks(c.root)
	for _, g := range grants {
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

func realOr(dir string) string {
	if real, ok := contain.RealPath(dir); ok {
		return real
	}
	return dir
}

var processExtensionLoader = sync.OnceValue(func() *wazero.Loader { return wazero.New(configs.Proxy, wire.NameProxy) })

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

func (s startedExtensions) register(registry agentports.ToolRegistry, keys []string, sanitizer contracts.Sanitizer) error {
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
	if unavailable != "" {
		return active
	}
	active.Doors = entry.Grants
	for _, d := range entry.Grants {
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
			started.offered = append(started.offered, offeredTools{extension: active, holds: check.holds(entry.Grants, isolated), tools: loaded.Description.Tools})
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
	text := fmt.Sprintf("%v. To start without it, run zest extension off %s", e.problem, e.name)
	if !e.noClean {
		text += ", or start once with --clean"
	}
	if e.configFile != "" {
		text += fmt.Sprintf(". It is set up in the file --config names, so add %s to a zest extension command", execution.CommandLine([]string{"--config", e.configFile}))
	}
	return text
}

func (e *refusedExtension) Unwrap() error {
	return e.problem
}

func (s *startedExtensions) openFolders(cfg configs.Config, root string, isolated bool) error {
	session := processExtensions()
	hidden := slices.Concat(zestFolders(cfg.Paths), []string{filepath.Dir(cfg.Paths.UserConfig())}, hiddenSystemFolders)
	if err := session.HideFolders(hidden); err != nil {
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
