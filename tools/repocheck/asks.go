package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

const patternType = "look"

var (
	ownDrawing   = []string{exceptionsFile, "part-field.go", "prompts.go", "sign-in.go", "welcome.go"}
	ownFunctions = []string{"model.panelLines", "model.detailLines", "model.rowUnder"}
	asksForOther = []string{"model.settlePoll"}
)

type noImports struct{}

func (noImports) Import(from string) (*types.Package, error) {
	return nil, errors.New(from + " isn't read: only the adapter's own names count")
}

type adapterTypes struct {
	info  types.Info
	scope *types.Scope
}

func typesOf(set *token.FileSet, files map[string]*ast.File) (adapterTypes, error) {
	read := adapterTypes{info: types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}}
	var parsed []*ast.File
	for _, name := range inOrder(files) {
		parsed = append(parsed, files[name])
	}
	checker := types.Config{Importer: noImports{}, Error: func(error) {}}
	adapter, err := checker.Check(screensPackage, set, parsed, &read.info)
	if adapter == nil {
		return adapterTypes{}, fmt.Errorf("reading the types of %s: %w", screensPackage, err)
	}
	read.scope = adapter.Scope()
	return read, nil
}

func (t adapterTypes) isOf(kind types.Type, name string) bool {
	if pointer, ok := kind.(*types.Pointer); ok {
		kind = pointer.Elem()
	}
	named, ok := kind.(*types.Named)
	return ok && named.Obj().Name() == name && named.Obj().Parent() == t.scope
}

func (t adapterTypes) givesAPattern(used *ast.Ident) bool {
	object := t.info.Uses[used]
	return object != nil && t.isOf(object.Type(), patternType)
}

func (t adapterTypes) called(used *ast.Ident) types.Object {
	object := t.info.Uses[used]
	if function, ok := object.(*types.Func); ok {
		return function.Origin()
	}
	if object != nil && object.Parent() == t.scope {
		return object
	}
	return nil
}

func nameOf(object types.Object) string {
	if function, ok := object.(*types.Func); ok {
		if of := function.Signature().Recv(); of != nil {
			kind := of.Type()
			if pointer, ok := kind.(*types.Pointer); ok {
				kind = pointer.Elem()
			}
			if named, ok := kind.(*types.Named); ok {
				return named.Obj().Name() + "." + object.Name()
			}
		}
	}
	return object.Name()
}

func whoAsks(read adapterTypes, files map[string]*ast.File) map[types.Object]string {
	uses, asks := map[types.Object][]types.Object{}, map[types.Object]string{}
	follow := func(self types.Object, body ast.Node) {
		ast.Inspect(body, func(n ast.Node) bool {
			if used, ok := n.(*ast.Ident); ok {
				if read.givesAPattern(used) {
					asks[self] = used.Name
				}
				if to := read.called(used); to != nil {
					uses[self] = append(uses[self], to)
				}
			}
			return true
		})
	}
	for _, name := range inOrder(files) {
		for _, decl := range files[name].Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Body != nil {
					follow(read.info.Defs[decl.Name], decl.Body)
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					if given, ok := spec.(*ast.ValueSpec); ok {
						for _, name := range given.Names {
							for _, value := range given.Values {
								follow(read.info.Defs[name], value)
							}
						}
					}
				}
			}
		}
	}
	for grown := true; grown; {
		grown = false
		for self, called := range uses {
			if asks[self] != "" {
				continue
			}
			for _, to := range called {
				if via := asks[to]; via != "" && !slices.Contains(asksForOther, nameOf(to)) {
					asks[self], grown = nameOf(to)+", which uses "+via, true
					break
				}
			}
		}
	}
	return asks
}

func asksAPattern(set *token.FileSet, files map[string]*ast.File, at func(token.Pos) string) ([]string, error) {
	read, err := typesOf(set, files)
	if err != nil {
		return nil, err
	}
	asks := whoAsks(read, files)
	if len(asks) == 0 {
		return nil, fmt.Errorf("no function of %s asks a pattern, so nothing was checked", screensPackage)
	}
	var problems []string
	for _, name := range ownDrawing {
		if files[name] == nil {
			problems = append(problems, fmt.Sprintf("tools/repocheck/asks.go: %s/%s isn't there any more: take it off ownDrawing", screensPackage, name))
			continue
		}
		ast.Inspect(files[name], func(n ast.Node) bool {
			used, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			to := read.called(used)
			via := asks[to]
			if read.givesAPattern(used) {
				via = used.Name
			}
			if via != "" && (to == nil || !slices.Contains(asksForOther, nameOf(to))) {
				problems = append(problems, fmt.Sprintf("%s: %s asks a pattern (it uses %s): what %s draws keeps Zest's own marks and colors", at(used.Pos()), used.Name, via, name))
			}
			return true
		})
	}
	defined := map[string]types.Object{}
	for _, object := range read.info.Defs {
		if object != nil && isFunction(object) {
			defined[nameOf(object)] = object
		}
	}
	for _, name := range ownFunctions {
		function := defined[name]
		switch {
		case function == nil:
			problems = append(problems, fmt.Sprintf("tools/repocheck/asks.go: %s has no %s any more: take it off ownFunctions", screensPackage, name))
		case asks[function] != "":
			problems = append(problems, fmt.Sprintf("%s: %s asks a pattern (it uses %s): what it draws keeps Zest's own marks and colors", at(function.Pos()), name, asks[function]))
		}
	}
	for _, name := range asksForOther {
		if function := defined[name]; function == nil || asks[function] == "" {
			problems = append(problems, fmt.Sprintf("tools/repocheck/asks.go: %s asks no pattern any more: take it off asksForOther", name))
		}
	}
	return problems, nil
}

func isFunction(o types.Object) bool {
	_, ok := o.(*types.Func)
	return ok
}
