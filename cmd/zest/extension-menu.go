package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const extensionMenuNo = "no, change nothing"

type extensionMenu struct {
	load    configLoader
	sources func() configs.Sources
	down    func() map[string]string
	inUse   func() []configs.Extension
}

func (e extensionMenu) manager(ctx context.Context, out *strings.Builder) *extensionManager {
	return &extensionManager{ctx: ctx, stdin: strings.NewReader(""), stdout: out, exitCode: new(int), load: e.load, sources: e.sources, loader: processExtensionLoader(), sanitizer: newSanitizer(), words: menuWords, declared: declaredInProcess}
}

func declaredInProcess(e configs.Extension) (agentdomain.ExtensionDescription, bool, error) {
	description, known := processExtensionLoader().Declared(e.SHA256)
	return description, known, nil
}

func (e extensionMenu) run(ctx context.Context, act func(*extensionManager) error) (string, error) {
	var out strings.Builder
	err := act(e.manager(ctx, &out))
	return out.String(), err
}

func (e extensionMenu) List(ctx context.Context) (tui.ExtensionList, error) {
	var out strings.Builder
	listed, cfg, err := e.manager(ctx, &out).listed()
	if err != nil {
		return tui.ExtensionList{}, err
	}
	list := tui.ExtensionList{File: cfg.Paths.UserConfig(), Entries: make([]tui.ExtensionEntry, len(listed))}
	down, inUse := e.down(), e.inUse()
	for i, l := range listed {
		waits := !slices.ContainsFunc(inUse, func(used configs.Extension) bool { return reflect.DeepEqual(used, cfg.User.Extensions[i]) })
		list.Entries[i] = tui.ExtensionEntry{Name: l.name, Waits: waits, On: l.on, Down: down[l.name], Kinds: l.kinds, Doors: l.doors, Unused: l.unused, Module: l.module, Copy: l.copied, Hash: l.hash, File: strings.TrimPrefix(l.file, ", ")}
	}
	return list, nil
}

func (e extensionMenu) Data(ctx context.Context, name string) (tui.ExtensionData, error) {
	var out strings.Builder
	m := e.manager(ctx, &out)
	cfg, err := m.config()
	if err != nil {
		return tui.ExtensionData{}, err
	}
	size, n, err := m.dataSize(cfg, name)
	if err != nil {
		return tui.ExtensionData{}, err
	}
	return tui.ExtensionData{Size: size, Stored: n > 0}, nil
}

func (e extensionMenu) Inspect(ctx context.Context, path string) (tui.ExtensionModule, error) {
	typed, err := typedPath(path)
	if err != nil {
		return tui.ExtensionModule{}, err
	}
	abs, err := filepath.Abs(typed)
	if err != nil {
		return tui.ExtensionModule{}, err
	}
	name := defaultExtensionName(abs)
	var out strings.Builder
	m := e.manager(ctx, &out)
	loaded, err := m.loader.Load(ctx, name, abs, "")
	if err != nil {
		return tui.ExtensionModule{}, m.failed(err)
	}
	return tui.ExtensionModule{Path: abs, Name: name, Kinds: loaded.Description.Kinds}, nil
}

func addOptionsOf(add tui.ExtensionAdd) addOptions {
	o := addOptions{name: add.Name, copy: add.Copy}
	for _, k := range add.Kinds {
		switch k {
		case configs.KindOutputFilter:
			o.filter = add.FilterTools
		case configs.KindCommandCheck:
			o.commandCheck = add.CheckTools
		case configs.KindEditCheck:
			o.editCheck = true
		case configs.KindTool:
			o.tool = true
		case configs.KindPanel:
			o.panel = true
		case configs.KindView:
			o.view = add.ViewTools
		case configs.KindAnswer:
			o.answer = true
		case configs.KindCommand:
			o.command = true
		case configs.KindCompletion:
			o.completion = true
		}
	}
	return o
}

func (e extensionMenu) CheckTools(ctx context.Context, add tui.ExtensionAdd) error {
	var out strings.Builder
	cfg, err := e.manager(ctx, &out).config()
	if err != nil {
		return err
	}
	use, err := addOptionsOf(add).use()
	if err != nil {
		return err
	}
	return use.CheckNames(cfg.User.Tools)
}

func (e extensionMenu) PlanAdd(ctx context.Context, add tui.ExtensionAdd) (tui.ExtensionPlan, error) {
	var out strings.Builder
	m := e.manager(ctx, &out)
	plan, err := m.planAdd(add.Path, addOptionsOf(add))
	if err != nil {
		return tui.ExtensionPlan{}, err
	}
	words := confirmWords(plan.loaded.Description.Doors, false)
	return tui.ExtensionPlan{
		Prompt:   m.gets(plan.entry.Use, plan.loaded.Description) + m.doorList(plan.entry.Name+" asks for:", plan.loaded.Description.Doors, nil),
		Question: words.question,
		Yes:      words.yes,
		No:       extensionMenuNo,
		Declined: words.declined,
		Apply: func(context.Context) (string, error) {
			err := m.finishAdd(plan)
			return out.String(), err
		},
	}, nil
}

func (e extensionMenu) PlanPin(ctx context.Context, name, path string) (tui.ExtensionPlan, error) {
	var out strings.Builder
	m := e.manager(ctx, &out)
	if path != "" {
		typed, err := typedPath(path)
		if err != nil {
			return tui.ExtensionPlan{}, err
		}
		path = typed
	}
	plan, pinned, err := m.planPin(name, path)
	if err != nil {
		return tui.ExtensionPlan{}, err
	}
	if pinned {
		return tui.ExtensionPlan{Done: out.String()}, nil
	}
	words := confirmWords(plan.loaded.Description.Doors, true)
	return tui.ExtensionPlan{
		Prompt:   m.gets(plan.updated.Use, plan.loaded.Description) + m.doorList(plan.heading, plan.loaded.Description.Doors, plan.entry.Grants),
		Question: words.question,
		Yes:      words.yes,
		No:       extensionMenuNo,
		Declined: words.declined,
		Apply: func(context.Context) (string, error) {
			err := m.finishPin(plan)
			return out.String(), err
		},
	}, nil
}

func (e extensionMenu) Turn(ctx context.Context, name string, on bool) (string, error) {
	return e.run(ctx, func(m *extensionManager) error { return m.turn(name, on) })
}

func (e extensionMenu) Clear(ctx context.Context, name string) (string, error) {
	return e.run(ctx, func(m *extensionManager) error { return m.clear(name) })
}

func (e extensionMenu) Remove(ctx context.Context, name string) (string, error) {
	return e.run(ctx, func(m *extensionManager) error { return m.remove(name) })
}

func typedPath(path string) (string, error) {
	rest, ok := strings.CutPrefix(path, "~/")
	if !ok {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("can't find your home folder for %s: %w", path, err)
	}
	return filepath.Join(home, rest), nil
}
