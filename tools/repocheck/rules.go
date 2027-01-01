package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const rulesCore = "internal/core/"

const exitCodes = "agent/domain.Exit"

var rulesSystems = []string{"darwin", "linux"}

type ruleEntry struct {
	rule, folder string
}

type rulePlace struct {
	file, function, comparison string
	line, column               int
}

type rulePlaces map[rulePlace]bool

type ruleUses map[ruleEntry]rulePlaces

type listedPackage struct {
	ImportPath, Dir, Export string
	GoFiles                 []string
	Module                  *struct {
		Path string
		Main bool
	}
}

type ruleReader struct {
	root, module string
	set          *token.FileSet
	imports      types.Importer
	outside      []listedPackage
}

func countRules(root string) ([]string, error) {
	uses, err := rulesUsed(root)
	if err != nil {
		return nil, err
	}
	rules, total := map[string]bool{}, 0
	for entry, places := range uses {
		rules[entry.rule] = true
		total += len(places)
	}
	fmt.Printf("repocheck rules: code outside the core compares with %d of its numbers itself, %d times, in %d pairs of a number and a folder\n", len(rules), total, len(uses))
	return nil, nil
}

func listRules(root string) ([]string, error) {
	uses, err := rulesUsed(root)
	if err != nil {
		return nil, err
	}
	previous := ""
	for _, entry := range uses.inOrder() {
		places := uses[entry]
		printRule(entry, &previous, strconv.Itoa(len(places)), places.inOrder())
	}
	return nil, nil
}

func newRules(operands []string) ([]string, error) {
	now, err := rulesUsed(operands[0])
	if err != nil {
		return nil, err
	}
	before, err := rulesUsed(operands[1])
	if err != nil {
		return nil, fmt.Errorf("the older code: %w", err)
	}
	previous, entries, added := "", 0, 0
	for _, entry := range now.inOrder() {
		places := now[entry].since(before[entry])
		if len(places) == 0 {
			continue
		}
		entries++
		added += len(now[entry]) - len(before[entry])
		printRule(entry, &previous, fmt.Sprintf("%d, before %d", len(now[entry]), len(before[entry])), places)
	}
	fmt.Printf("repocheck rules: %d new report(s), each one number of the core in one folder, with %d more comparison(s)\n", entries, added)
	return nil, nil
}

func printRule(entry ruleEntry, previous *string, count string, places []rulePlace) {
	if entry.rule != *previous {
		fmt.Println(entry.rule)
		*previous = entry.rule
	}
	fmt.Printf("  %s: %s\n", entry.folder, count)
	for len(places) > 0 {
		file := places[0].file
		var lines []string
		for len(places) > 0 && places[0].file == file {
			lines, places = append(lines, strconv.Itoa(places[0].line)), places[1:]
		}
		fmt.Printf("    %s:%s\n", file, strings.Join(lines, ","))
	}
}

func (u ruleUses) inOrder() []ruleEntry {
	return slices.SortedFunc(maps.Keys(u), func(a, b ruleEntry) int {
		return cmp.Or(cmp.Compare(a.rule, b.rule), cmp.Compare(a.folder, b.folder))
	})
}

func (p rulePlaces) inOrder() []rulePlace {
	return slices.SortedFunc(maps.Keys(p), func(a, b rulePlace) int {
		return cmp.Or(cmp.Compare(a.file, b.file), cmp.Compare(a.line, b.line), cmp.Compare(a.column, b.column))
	})
}

func (p rulePlaces) since(before rulePlaces) []rulePlace {
	if len(p) <= len(before) {
		return nil
	}
	places := p.inOrder()
	for _, same := range []func(rulePlace) rulePlace{
		func(p rulePlace) rulePlace {
			return rulePlace{file: p.file, function: p.function, comparison: p.comparison}
		},
		func(p rulePlace) rulePlace { return rulePlace{file: p.file, function: p.function} },
	} {
		places, before = unmatched(places, before, same)
	}
	return places
}

func unmatched(now []rulePlace, before rulePlaces, same func(rulePlace) rulePlace) ([]rulePlace, rulePlaces) {
	known := map[rulePlace][]rulePlace{}
	for _, place := range before.inOrder() {
		known[same(place)] = append(known[same(place)], place)
	}
	left := maps.Clone(before)
	return slices.DeleteFunc(now, func(place rulePlace) bool {
		older := known[same(place)]
		if len(older) == 0 {
			return false
		}
		delete(left, older[0])
		known[same(place)] = older[1:]
		return true
	}), left
}

func rulesUsed(root string) (ruleUses, error) {
	found, failed := make([]ruleUses, len(rulesSystems)), make([]error, len(rulesSystems))
	var working sync.WaitGroup
	for i, system := range rulesSystems {
		working.Go(func() {
			var err error
			if found[i], err = rulesUsedOn(system, root); err != nil {
				failed[i] = fmt.Errorf("for %s: %w", system, err)
			}
		})
	}
	working.Wait()
	together := ruleUses{}
	for _, uses := range found {
		for entry, places := range uses {
			together.add(entry, places)
		}
	}
	return together, errors.Join(failed...)
}

func (u ruleUses) add(entry ruleEntry, places rulePlaces) {
	if u[entry] == nil {
		u[entry] = rulePlaces{}
	}
	maps.Copy(u[entry], places)
}

func rulesUsedOn(system, root string) (ruleUses, error) {
	reader, err := listRulePackages(system, root)
	if err != nil {
		return nil, err
	}
	uses := ruleUses{}
	for _, p := range reader.outside {
		if err := reader.read(p, uses); err != nil {
			return nil, err
		}
	}
	return uses, nil
}

func listRulePackages(system, root string) (*ruleReader, error) {
	list := exec.Command("go", "list", "-trimpath", "-export", "-deps", "-json=ImportPath,Dir,Export,GoFiles,Module", "./...")
	list.Dir = root
	list.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0", "GOOS="+system)
	list.Stderr = os.Stderr
	out, err := list.Output()
	if err != nil {
		return nil, fmt.Errorf("go list in %s: %w", root, err)
	}
	reader := &ruleReader{root: root, set: token.NewFileSet()}
	exports := map[string]string{}
	inCore := 0
	for decoder := json.NewDecoder(strings.NewReader(string(out))); ; {
		var p listedPackage
		if err := decoder.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list in %s: %w", root, err)
		}
		exports[p.ImportPath] = p.Export
		if p.Module == nil || !p.Module.Main {
			continue
		}
		reader.module = p.Module.Path + "/"
		if strings.HasPrefix(p.ImportPath, reader.module+rulesCore) {
			inCore++
		} else {
			reader.outside = append(reader.outside, p)
		}
	}
	if inCore == 0 || len(reader.outside) == 0 {
		return nil, fmt.Errorf("%s has %d package(s) in %s and %d outside it, so there is nothing to compare", root, inCore, rulesCore, len(reader.outside))
	}
	reader.imports = importer.ForCompiler(reader.set, "gc", func(path string) (io.ReadCloser, error) {
		return os.Open(exports[path])
	})
	return reader, nil
}

func (r *ruleReader) read(p listedPackage, uses ruleUses) error {
	var files []*ast.File
	for _, name := range p.GoFiles {
		file, err := parser.ParseFile(r.set, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		files = append(files, file)
	}
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	config := types.Config{Importer: r.imports}
	if _, err := config.Check(p.ImportPath, r.set, files, info); err != nil {
		return err
	}
	folder := strings.TrimPrefix(p.ImportPath, r.module)
	numbers := comparedNumbers{info: info, given: givenValues(files, info), core: r.module + rulesCore}
	for _, file := range files {
		for _, decl := range file.Decls {
			function := declaredFunction(decl)
			ast.Inspect(decl, func(n ast.Node) bool {
				for _, side := range numbers.compared(n) {
					numbers.find(side, token.NoPos, func(number string, pos token.Pos) {
						at := r.set.Position(pos)
						place := rulePlace{filepath.Base(at.Filename), function, comparisonText(n), at.Line, at.Column}
						uses.add(ruleEntry{rule: number, folder: folder}, rulePlaces{place: true})
					})
				}
				return true
			})
		}
	}
	return nil
}

func declaredFunction(decl ast.Decl) string {
	function, ok := decl.(*ast.FuncDecl)
	switch {
	case !ok:
		return ""
	case function.Recv == nil:
		return function.Name.Name
	}
	return types.ExprString(function.Recv.List[0].Type) + "." + function.Name.Name
}

func comparisonText(n ast.Node) string {
	switch node := n.(type) {
	case ast.Expr:
		return types.ExprString(node)
	case *ast.SwitchStmt:
		return types.ExprString(node.Tag)
	}
	return ""
}

type comparedNumbers struct {
	info  *types.Info
	given map[types.Object]ast.Expr
	core  string
}

func givenValues(files []*ast.File, info *types.Info) map[types.Object]ast.Expr {
	given := map[types.Object]ast.Expr{}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.ValueSpec:
				if len(node.Names) == len(node.Values) {
					for i, name := range node.Names {
						given[info.Defs[name]] = node.Values[i]
					}
				}
			case *ast.AssignStmt:
				if len(node.Lhs) == len(node.Rhs) {
					for i, left := range node.Lhs {
						if name, ok := left.(*ast.Ident); ok && info.Defs[name] != nil {
							given[info.Defs[name]] = node.Rhs[i]
						}
					}
				}
			}
			return true
		})
	}
	return given
}

func (c comparedNumbers) compared(n ast.Node) []ast.Expr {
	switch node := n.(type) {
	case *ast.BinaryExpr:
		if comparesNumbers(node.Op) {
			return []ast.Expr{node.X, node.Y}
		}
	case *ast.CallExpr:
		if c.choosesOne(node) {
			return node.Args
		}
	case *ast.SwitchStmt:
		if node.Tag == nil {
			return nil
		}
		sides := []ast.Expr{node.Tag}
		for _, clause := range node.Body.List {
			if in, ok := clause.(*ast.CaseClause); ok {
				sides = append(sides, in.List...)
			}
		}
		return sides
	}
	return nil
}

func comparesNumbers(op token.Token) bool {
	return slices.Contains([]token.Token{token.LSS, token.LEQ, token.GTR, token.GEQ, token.EQL, token.NEQ}, op)
}

func (c comparedNumbers) choosesOne(call *ast.CallExpr) bool {
	name, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	builtin, ok := c.info.Uses[name].(*types.Builtin)
	return ok && (builtin.Name() == "min" || builtin.Name() == "max")
}

func (c comparedNumbers) find(e ast.Expr, at token.Pos, found func(number string, at token.Pos)) {
	switch node := e.(type) {
	case *ast.ParenExpr:
		c.find(node.X, at, found)
	case *ast.UnaryExpr:
		c.find(node.X, at, found)
	case *ast.BinaryExpr:
		if !comparesNumbers(node.Op) {
			c.find(node.X, at, found)
			c.find(node.Y, at, found)
		}
	case *ast.CallExpr:
		if c.info.Types[node.Fun].IsType() {
			c.find(node.Args[0], at, found)
		} else if method, ok := node.Fun.(*ast.SelectorExpr); ok {
			c.find(method.X, at, found)
		}
	case *ast.SelectorExpr:
		c.find(node.Sel, at, found)
	case *ast.Ident:
		used := c.info.Uses[node]
		if at == token.NoPos {
			at = node.Pos()
		}
		if number, ok := c.coreNumber(used); ok {
			found(number, at)
		} else if value, ok := c.given[used]; ok {
			c.find(value, at, found)
		}
	}
}

func (c comparedNumbers) coreNumber(used types.Object) (string, bool) {
	if used == nil || used.Pkg() == nil || used.Parent() != used.Pkg().Scope() {
		return "", false
	}
	folder, inCore := strings.CutPrefix(used.Pkg().Path(), c.core)
	number := folder + "." + used.Name()
	switch used.(type) {
	case *types.Const, *types.Var:
		return number, inCore && isNumber(used.Type()) && !strings.HasPrefix(number, exitCodes)
	}
	return "", false
}

func isNumber(t types.Type) bool {
	if named, ok := types.Unalias(t).(*types.Named); ok {
		return named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "time" && named.Obj().Name() == "Duration"
	}
	basic, ok := t.Underlying().(*types.Basic)
	return ok && basic.Info()&(types.IsInteger|types.IsFloat) != 0 && t != types.Typ[types.UntypedRune]
}
