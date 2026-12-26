package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/tui"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const extensionMenuNo = "no, change nothing"

type extensionMenu struct {
	load    configLoader
	sources func() configs.Sources
	edited  func() error
	down    func() map[string]string
}

func (e extensionMenu) manager(ctx context.Context, out *strings.Builder) *extensionManager {
	return &extensionManager{ctx: ctx, stdin: strings.NewReader(""), stdout: out, exitCode: new(int), load: e.load, sources: e.sources, loader: processExtensionLoader(), sanitizer: newSanitizer(), words: menuWords, declared: declaredInProcess}
}

func declaredInProcess(e configs.Extension) ([]permission.Door, bool, error) {
	doors, known := processExtensionLoader().Declared(e.SHA256)
	return doors, known, nil
}

func (e extensionMenu) run(ctx context.Context, act func(*extensionManager) error) (string, error) {
	var out strings.Builder
	if err := act(e.manager(ctx, &out)); err != nil {
		return out.String(), err
	}
	return out.String(), e.taken()
}

func (e extensionMenu) taken() error {
	if err := e.edited(); err != nil {
		return fmt.Errorf("the change is written, but this session couldn't read it back for its next session: %w", err)
	}
	return nil
}

func (e extensionMenu) List(ctx context.Context) (tui.ExtensionList, error) {
	var out strings.Builder
	listed, cfg, err := e.manager(ctx, &out).listed()
	if err != nil {
		return tui.ExtensionList{}, err
	}
	list := tui.ExtensionList{File: cfg.Paths.UserConfig(), Entries: make([]tui.ExtensionEntry, len(listed))}
	down := e.down()
	for i, l := range listed {
		list.Entries[i] = tui.ExtensionEntry{Name: l.name, On: l.on, Down: down[l.name], Kinds: l.kinds, Doors: l.doors, Unused: l.unused, Module: l.module, Copy: l.copied, Hash: l.hash, File: strings.TrimPrefix(l.file, ", ")}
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
	kinds := slices.DeleteFunc(slices.Clone(loaded.Description.Kinds), func(k string) bool {
		return !slices.Contains([]string{configs.KindOutputFilter, configs.KindCommandCheck, configs.KindEditCheck, configs.KindTool}, k)
	})
	return tui.ExtensionModule{Path: abs, Name: name, Kinds: kinds}, nil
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
		Prompt:   m.doorList(plan.entry.Name+" asks for:", plan.loaded.Description.Doors, nil),
		Question: words.question,
		Yes:      words.yes,
		No:       extensionMenuNo,
		Declined: words.declined,
		Apply: func(context.Context) (string, error) {
			if err := m.finishAdd(plan); err != nil {
				return out.String(), err
			}
			return out.String(), e.taken()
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
		Prompt:   m.doorList(plan.heading, plan.loaded.Description.Doors, plan.entry.Grants),
		Question: words.question,
		Yes:      words.yes,
		No:       extensionMenuNo,
		Declined: words.declined,
		Apply: func(context.Context) (string, error) {
			if err := m.finishPin(plan); err != nil {
				return out.String(), err
			}
			return out.String(), e.taken()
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
