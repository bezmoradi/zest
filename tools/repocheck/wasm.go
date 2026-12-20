package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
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
	wasmInstantiateCall  = "InstantiateModule"
	wasmCloseOnDoneCall  = "WithCloseOnContextDone"
	wasmDebugInfoCall    = "WithDebugInfoEnabled"
	wasmArgsCall         = "WithArgs"
	wasmCompilerRuntime  = "NewRuntimeConfigCompiler"
	wasmDefaultRuntime   = "NewRuntimeConfig"
	wasmNetPackage       = "net"
	wasmTLSPackage       = "crypto/tls"
	wasmHTTPDoorFile     = "http.go"
	wasmNetDoorFile      = "net.go"
	wasmRequiredArgument = 1
)

var (
	wasmForbiddenCalls = []string{"WithDirMount", "WithReadOnlyDirMount", wasmCompilerRuntime, wasmDefaultRuntime}
	wasmGrantOnlyCalls = []string{"WithEnv", "WithSysWalltime", "WithSysNanotime", "WithNanosleep", "WithSysNanosleep", "WithRandSource", "WithSysFSMount"}
	wasmSocketNames    = map[string][]string{wasmNetPackage: {"Dial", "DialTCP", "DialUDP", "DialIP", "DialUnix", "DialTimeout", "Listen", "ListenTCP", "ListenUDP", "ListenIP", "ListenUnix", "ListenUnixgram", "ListenPacket", "ListenMulticastUDP", "Dialer", "ListenConfig"}, wasmTLSPackage: {"Dial", "DialWithDialer", "Listen", "Dialer"}}
)

type wasmFile struct {
	name    string
	file    *ast.File
	imports map[string]string
}

func checkWasm(dir string) ([]string, error) {
	fset := token.NewFileSet()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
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
		wf := wasmFile{name: filepath.Base(path), file: f, imports: map[string]string{}}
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
		for local, ipath := range wf.imports {
			if ipath == wasmSockPackage {
				report(wf.file.Package, "imports %s (as %s): extensions never get WASI sockets", wasmSockPackage, local)
			}
		}
		for _, decl := range wf.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			wasmCheckFunc(wf, fn, consts, report, required)
		}
	}
	for _, want := range []string{wasmCloseOnDoneCall, wasmDebugInfoCall} {
		if !required[want] {
			problems = append(problems, fmt.Sprintf("%s: %s doesn't call %s with the required value", dir, wasmRuntimeFunction, want))
		}
	}
	return problems, nil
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

func wasmCheckFunc(wf wasmFile, fn *ast.FuncDecl, consts map[string]string, report func(token.Pos, string, ...any), required map[string]bool) {
	allocated := map[string]bool{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.AssignStmt:
			if len(node.Rhs) == 1 && len(node.Lhs) >= 1 {
				if call, ok := node.Rhs[0].(*ast.CallExpr); ok && calleeName(call) == wasmAllocatorFunc {
					if id, ok := node.Lhs[0].(*ast.Ident); ok {
						allocated[id.Name] = true
					}
				}
			}
		case *ast.SelectorExpr:
			if pkg, ok := node.X.(*ast.Ident); ok {
				if names, watched := wasmSocketNames[wf.imports[pkg.Name]]; watched && slices.Contains(names, node.Sel.Name) && wf.name != wasmHTTPDoorFile && wf.name != wasmNetDoorFile {
					report(node.Pos(), "uses %s.%s outside %s and %s, the door files that check their grants", pkg.Name, node.Sel.Name, wasmHTTPDoorFile, wasmNetDoorFile)
				}
			}
		case *ast.CallExpr:
			wasmCheckCall(wf, fn, node, consts, allocated, report, required)
		}
		return true
	})
}

func calleeName(call *ast.CallExpr) string {
	switch f := call.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

func wasmCheckCall(wf wasmFile, fn *ast.FuncDecl, call *ast.CallExpr, consts map[string]string, allocated map[string]bool, report func(token.Pos, string, ...any), required map[string]bool) {
	name := calleeName(call)
	switch {
	case slices.Contains(wasmForbiddenCalls, name):
		report(call.Pos(), "calls %s, which the extension runtime never uses (interpreter only, no host folder mounts)", name)
	case slices.Contains(wasmGrantOnlyCalls, name) && fn.Name.Name != wasmGrantFunction:
		report(call.Pos(), "calls %s outside %s, the one function that applies grants", name, wasmGrantFunction)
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
	case (name == wasmCloseOnDoneCall || name == wasmDebugInfoCall) && fn.Name.Name == wasmRuntimeFunction:
		want := "true"
		if name == wasmDebugInfoCall {
			want = "false"
		}
		if len(call.Args) == 1 {
			if id, ok := call.Args[0].(*ast.Ident); ok && id.Name == want {
				required[name] = true
			}
		}
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && strings.HasPrefix(sel.Sel.Name, "NewRuntime") {
		if pkg, ok := sel.X.(*ast.Ident); ok && wf.imports[pkg.Name] == wasmRuntimePackage && fn.Name.Name != wasmRuntimeFunction && sel.Sel.Name != "NewRuntimeWithConfig" {
			report(call.Pos(), "builds a runtime config outside %s", wasmRuntimeFunction)
		}
	}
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
