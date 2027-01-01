package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	wasmExtensionArg     = "zest-extension"
	wasmGrantFunction    = "applyGrants"
	wasmRuntimeFunction  = "runtimeConfig"
	wasmAllocatorFunc    = "instanceContext"
	wasmRuntimePackage   = "github.com/tetratelabs/wazero"
	wasmSockPackage      = "github.com/tetratelabs/wazero/experimental/sock"
	wasmHostModuleCall   = "Instantiate"
	wasmInstantiateCall  = "InstantiateModule"
	wasmCloseOnDoneCall  = "WithCloseOnContextDone"
	wasmDebugInfoCall    = "WithDebugInfoEnabled"
	wasmArgsCall         = "WithArgs"
	wasmCompilerRuntime  = "NewRuntimeConfigCompiler"
	wasmDefaultRuntime   = "NewRuntimeConfig"
	wasmNetworkFolder    = "network"
	wasmRequiredArgument = 1
)

var (
	wasmForbiddenNames = []string{"WithDirMount", "WithReadOnlyDirMount", "WithFS", "WithFSMount", "NewRuntime", "InstantiateWithConfig", wasmCompilerRuntime, wasmDefaultRuntime}
	wasmGrantOnlyNames = []string{"WithEnv", "WithSysWalltime", "WithSysNanotime", "WithNanosleep", "WithSysNanosleep", "WithRandSource", "WithSysFSMount"}
	wasmCalledNames    = []string{wasmArgsCall, wasmInstantiateCall, wasmHostModuleCall, wasmCloseOnDoneCall, wasmDebugInfoCall}
	wasmAddressOnly    = []string{"net/netip", "net/url"}
	wasmOtherNetwork   = []string{"crypto/tls", "log/syslog"}
)

type wasmFile struct {
	folder  string
	file    *ast.File
	imports map[string]string
}

func checkWasm(dir string) ([]string, error) {
	fset := token.NewFileSet()
	paths, err := goFilesUnder(dir)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no Go file in %s", dir)
	}
	var files []wasmFile
	consts := map[string]string{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		f, err := parser.ParseFile(fset, path, data, 0)
		if err != nil {
			return nil, err
		}
		folder, err := filepath.Rel(dir, filepath.Dir(path))
		if err != nil {
			return nil, err
		}
		wf := wasmFile{folder: folder, file: f, imports: map[string]string{}}
		for _, imp := range f.Imports {
			ipath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return nil, fmt.Errorf("%s: import path %s: %w", path, imp.Path.Value, err)
			}
			local := filepath.Base(ipath)
			if imp.Name != nil {
				local = imp.Name.Name
			}
			wf.imports[local] = ipath
		}
		files = append(files, wf)
		if err := collectStringConsts(f, consts); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	var problems []string
	report := func(pos token.Pos, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("%s: %s", fset.Position(pos), fmt.Sprintf(format, args...)))
	}
	required := map[string]bool{}
	for _, wf := range files {
		for _, imp := range wf.file.Imports {
			ipath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return nil, fmt.Errorf("%s: import path %s: %w", fset.Position(imp.Pos()), imp.Path.Value, err)
			}
			if ipath == wasmSockPackage {
				report(imp.Pos(), "imports %s: extensions never get WASI sockets", wasmSockPackage)
			}
			if imp.Name != nil && imp.Name.Name == "." && strings.HasPrefix(ipath, wasmRuntimePackage) {
				report(imp.Pos(), "imports %s with a dot, which hides its names from this check", ipath)
			}
			if wasmOpensConnections(ipath) && wf.folder != wasmNetworkFolder {
				report(imp.Pos(), "imports %s outside %s, the one package that may open a connection for an extension", ipath, filepath.Join(dir, wasmNetworkFolder))
			}
		}
		for _, decl := range wf.file.Decls {
			wasmCheckDecl(wf, decl, consts, report, required)
		}
	}
	for _, want := range []string{wasmCloseOnDoneCall, wasmDebugInfoCall} {
		if !required[want] {
			problems = append(problems, fmt.Sprintf("%s: %s doesn't call %s with the required value", dir, wasmRuntimeFunction, want))
		}
	}
	return problems, nil
}

func goFilesUnder(dir string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && filepath.Ext(path) == ".go" {
			paths = append(paths, path)
		}
		return err
	})
	return paths, err
}

func wasmOpensConnections(ipath string) bool {
	if slices.Contains(wasmAddressOnly, ipath) {
		return false
	}
	return ipath == "net" || strings.HasPrefix(ipath, "net/") || slices.Contains(wasmOtherNetwork, ipath)
}

func collectStringConsts(f *ast.File, consts map[string]string) error {
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, n := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				value, err := strconv.Unquote(lit.Value)
				if err != nil {
					return fmt.Errorf("constant %s: %w", n.Name, err)
				}
				consts[n.Name] = value
			}
		}
	}
	return nil
}

func wasmCheckDecl(wf wasmFile, decl ast.Decl, consts map[string]string, report func(token.Pos, string, ...any), required map[string]bool) {
	function := ""
	if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
		function = fn.Name.Name
	}
	allocated := map[string]bool{}
	called := map[ast.Node]bool{}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.AssignStmt:
			if len(node.Lhs) == 0 {
				return true
			}
			for _, left := range node.Lhs {
				if id, ok := left.(*ast.Ident); ok {
					delete(allocated, id.Name)
				}
			}
			if id, ok := node.Lhs[0].(*ast.Ident); ok && len(node.Rhs) == 1 {
				if call, ok := node.Rhs[0].(*ast.CallExpr); ok && calleeName(call) == wasmAllocatorFunc {
					allocated[id.Name] = true
				}
			}
		case *ast.CallExpr:
			called[ast.Unparen(node.Fun)] = true
			wasmCheckCall(function, node, consts, allocated, report, required)
		case *ast.SelectorExpr:
			wasmCheckName(wf, function, node, called[node], report)
		}
		return true
	})
}

func wasmCheckName(wf wasmFile, function string, sel *ast.SelectorExpr, called bool, report func(token.Pos, string, ...any)) {
	name := sel.Sel.Name
	fromRuntime := false
	if pkg, ok := sel.X.(*ast.Ident); ok {
		fromRuntime = wf.imports[pkg.Name] == wasmRuntimePackage
	}
	switch {
	case slices.Contains(wasmForbiddenNames, name):
		report(sel.Pos(), "uses %s, which the extension runtime never does (interpreter only, no host folder mounts, capped memory)", name)
	case slices.Contains(wasmGrantOnlyNames, name) && function != wasmGrantFunction:
		report(sel.Pos(), "uses %s outside %s, the one function that applies grants", name, wasmGrantFunction)
	case !called && slices.Contains(wasmCalledNames, name):
		report(sel.Pos(), "uses %s without calling it there, which hides its arguments from this check", name)
	case strings.HasPrefix(name, "NewRuntime") && name != "NewRuntimeWithConfig" && fromRuntime && function != wasmRuntimeFunction:
		report(sel.Pos(), "builds a runtime config outside %s", wasmRuntimeFunction)
	}
}

func calleeName(call *ast.CallExpr) string {
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

func wasmCheckCall(function string, call *ast.CallExpr, consts map[string]string, allocated map[string]bool, report func(token.Pos, string, ...any), required map[string]bool) {
	name := calleeName(call)
	switch {
	case name == wasmArgsCall:
		if len(call.Args) != wasmRequiredArgument || stringValue(call.Args[0], consts) != wasmExtensionArg {
			report(call.Pos(), "calls %s with anything but the one argument %q", wasmArgsCall, wasmExtensionArg)
		}
	case name == wasmInstantiateCall:
		if len(call.Args) == 0 {
			report(call.Pos(), "calls %s without a context", wasmInstantiateCall)
			return
		}
		if id, ok := call.Args[0].(*ast.Ident); !ok || !allocated[id.Name] {
			report(call.Pos(), "calls %s with a context %s didn't make, so the instance's memory isn't capped", wasmInstantiateCall, wasmAllocatorFunc)
		}
	case name == wasmHostModuleCall && len(call.Args) != wasmRequiredArgument:
		report(call.Pos(), "calls %s with a module's bytes, so the instance's memory isn't capped; use %s", wasmHostModuleCall, wasmInstantiateCall)
	case name == wasmCloseOnDoneCall || name == wasmDebugInfoCall:
		want := strconv.FormatBool(name == wasmCloseOnDoneCall)
		if len(call.Args) != wasmRequiredArgument || !isNamed(call.Args[0], want) {
			report(call.Pos(), "calls %s with anything but %s", name, want)
		} else if function == wasmRuntimeFunction {
			required[name] = true
		}
	}
}

func isNamed(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func stringValue(e ast.Expr, consts map[string]string) string {
	switch v := e.(type) {
	case *ast.BasicLit:
		if s, err := strconv.Unquote(v.Value); err == nil {
			return s
		}
	case *ast.Ident:
		return consts[v.Name]
	}
	return ""
}
