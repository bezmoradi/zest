package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	itemsPackage    = "internal/adapters/frontends/parts"
	contractPackage = "internal/core/screen/domain"
	contractImport  = "github.com/bezmoradi/zest/" + contractPackage
	contractDraw    = "Draw"
	itemsFunction   = "Items"
	patternFunction = "Conversation"
	layoutFile      = "default-layout.go"
	layoutEmbed     = "default.json"
	embedDirective  = "//go:embed "
)

var (
	contractGiven = []string{"Drawing", "Report"}
	itemImports   = []string{contractImport, "strconv", "strings"}
	itemWords     = map[string]string{"panel.go": "model"}
	carriedTypes  = []string{"string", "bool", "int", "int64"}
)

func checkItems(root string) ([]string, error) {
	set := token.NewFileSet()
	items, err := parsedFiles(set, root, itemsPackage)
	if err != nil {
		return nil, err
	}
	contract, err := parsedFiles(set, root, contractPackage)
	if err != nil {
		return nil, err
	}
	screens, err := parsedFiles(set, root, screensPackage)
	if err != nil {
		return nil, err
	}
	at := func(pos token.Pos) string {
		where := set.Position(pos)
		if short, err := filepath.Rel(root, where.Filename); err == nil {
			where.Filename = filepath.ToSlash(short)
		}
		return where.String()
	}
	names, unlisted, err := itemNames(items, at)
	if err != nil {
		return nil, err
	}
	lost, checked, err := lostOnTheWay(contract, at)
	if err != nil {
		return nil, err
	}
	fed, err := takesNothing(items, at)
	if err != nil {
		return nil, err
	}
	marks := marksOf(items)
	beside, err := besideThePatterns(screens, marks, at)
	if err != nil {
		return nil, err
	}
	apart, err := keptApart(screens, contract, marks, at)
	if err != nil {
		return nil, err
	}
	asking, err := asksAPattern(set, screens, at)
	if err != nil {
		return nil, err
	}
	problems := slices.Concat(fed, beside, apart, asking, safetyKept(screens, contract, at), unlisted, reachesOut(items, contract, at), namedInScreens(screens, names, at), lost)
	fmt.Fprintf(os.Stderr, "repocheck items: %d item(s) and %d type(s) of the contract checked\n", len(names), checked)
	return problems, nil
}

func parsedFiles(set *token.FileSet, root, folder string) (map[string]*ast.File, error) {
	paths, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(folder), "*.go"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no Go file in %s", folder)
	}
	files := map[string]*ast.File{}
	for _, found := range paths {
		file, err := parser.ParseFile(set, found, nil, parser.SkipObjectResolution|parser.ParseComments)
		if err != nil {
			return nil, err
		}
		files[filepath.Base(found)] = file
	}
	return files, nil
}

func inOrder(files map[string]*ast.File) []string {
	return slices.Sorted(maps.Keys(files))
}

func reachesOut(files, contract map[string]*ast.File, at func(token.Pos) string) []string {
	offered := map[string]bool{}
	for _, file := range contract {
		for _, decl := range file.Decls {
			if general, ok := decl.(*ast.GenDecl); ok && (general.Tok == token.TYPE || general.Tok == token.CONST) {
				for _, spec := range general.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						offered[spec.Name.Name] = true
					case *ast.ValueSpec:
						for _, name := range spec.Names {
							offered[name.Name] = true
						}
					}
				}
			}
		}
	}
	var problems []string
	for _, name := range inOrder(files) {
		contractName := path.Base(contractImport)
		for _, imported := range files[name].Imports {
			from, err := strconv.Unquote(imported.Path.Value)
			switch {
			case err != nil || !slices.Contains(itemImports, from):
				problems = append(problems, fmt.Sprintf("%s: an item may import only %s, not %s: it is drawn from the data it gets and nothing else", at(imported.Pos()), strings.Join(itemImports, ", "), imported.Path.Value))
			case imported.Name != nil && imported.Name.Name == ".":
				problems = append(problems, fmt.Sprintf("%s: an import with a dot hides from this check what an item uses", at(imported.Pos())))
			case from == contractImport && imported.Name != nil:
				contractName = imported.Name.Name
			}
		}
		ast.Inspect(files[name], func(n ast.Node) bool {
			if used, ok := n.(*ast.SelectorExpr); ok {
				if from, ok := used.X.(*ast.Ident); ok && from.Name == contractName && !offered[used.Sel.Name] {
					problems = append(problems, fmt.Sprintf("%s: an item uses only the types and constants of the contract, not %s.%s: that can hand it what its data doesn't hold", at(used.Pos()), contractName, used.Sel.Name))
				}
			}
			return true
		})
		for _, decl := range files[name].Decls {
			if general, ok := decl.(*ast.GenDecl); ok && general.Tok == token.VAR {
				problems = append(problems, fmt.Sprintf("%s: a variable of the package can hand an item what its data doesn't hold: use a constant or the data", at(general.Pos())))
			}
		}
	}
	return problems
}

func itemNames(files map[string]*ast.File, at func(token.Pos) string) (names, problems []string, err error) {
	functions := map[string]*ast.FuncDecl{}
	for _, file := range files {
		for _, decl := range file.Decls {
			if function, ok := decl.(*ast.FuncDecl); ok && function.Recv == nil {
				functions[function.Name.Name] = function
			}
		}
	}
	given := functions[itemsFunction]
	if given == nil {
		return nil, nil, fmt.Errorf("%s has no function %s, which lists the items", itemsPackage, itemsFunction)
	}
	list := listGiven(given)
	if list == nil || given.Type.Params.NumFields() > 0 {
		return nil, []string{fmt.Sprintf("%s: %s takes nothing and only returns one list: whatever is handed in or done here reaches the items past their data", at(given.Pos()), itemsFunction)}, nil
	}
	for _, element := range list.Elts {
		fields := map[string]ast.Expr{}
		if literal, ok := element.(*ast.CompositeLit); ok {
			for _, field := range literal.Elts {
				if pair, ok := field.(*ast.KeyValueExpr); ok {
					if key, ok := pair.Key.(*ast.Ident); ok {
						fields[key.Name] = pair.Value
					}
				}
			}
		}
		name, named := literalText(fields["Name"])
		draw, plain := fields[contractDraw].(*ast.Ident)
		if !named || !plain || functions[draw.Name] == nil {
			problems = append(problems, fmt.Sprintf("%s: an item is {Name: \"its name\", %s: a function of this package}, so that the checks can read it", at(element.Pos()), contractDraw))
			continue
		}
		names = append(names, name)
	}
	if len(names)+len(problems) == 0 {
		return nil, nil, fmt.Errorf("%s lists no item", itemsPackage)
	}
	return names, problems, nil
}

func listGiven(function *ast.FuncDecl) *ast.CompositeLit {
	if function.Body == nil || len(function.Body.List) != 1 {
		return nil
	}
	back, ok := function.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(back.Results) != 1 {
		return nil
	}
	if list, ok := back.Results[0].(*ast.CompositeLit); ok {
		return list
	}
	return nil
}

func namedInScreens(files map[string]*ast.File, names []string, at func(token.Pos) string) []string {
	var problems []string
	if files[layoutFile] == nil {
		return []string{fmt.Sprintf("%s has no %s, the one file that may name an item", screensPackage, layoutFile)}
	}
	for _, decl := range files[layoutFile].Decls {
		if general, ok := decl.(*ast.GenDecl); !ok || !importsContract(general) && (general.Tok != token.VAR || len(general.Specs) != 1) {
			problems = append(problems, fmt.Sprintf("%s: %s holds only the one table: anything else can carry an item's name out of it", at(decl.Pos()), layoutFile))
		}
	}
	for _, name := range inOrder(files) {
		for _, group := range files[name].Comments {
			for _, line := range group.List {
				if embedded, ok := strings.CutPrefix(line.Text, embedDirective); ok && strings.TrimSpace(embedded) != layoutEmbed {
					problems = append(problems, fmt.Sprintf("%s: %s embeds only %s, the layout as a theme file: another file can name an item past this check", at(line.Pos()), screensPackage, layoutEmbed))
				}
			}
		}
	}
	for _, name := range inOrder(files) {
		if name == layoutFile {
			continue
		}
		excused := false
		ast.Inspect(files[name], func(n ast.Node) bool {
			if _, imports := n.(*ast.ImportSpec); imports {
				return false
			}
			literal, ok := n.(*ast.BasicLit)
			if !ok {
				return true
			}
			text, ok := literalText(literal)
			switch {
			case !ok || !slices.Contains(names, text):
			case itemWords[name] == text:
				excused = true
			default:
				problems = append(problems, fmt.Sprintf("%s: %s is the name of an item, and only %s and %s may name one: every item is treated alike", at(literal.Pos()), literal.Value, layoutEmbed, layoutFile))
			}
			return true
		})
		if itemWords[name] != "" && !excused {
			problems = append(problems, fmt.Sprintf("tools/repocheck/items.go: %s/%s doesn't need its exception for %q any more", screensPackage, name, itemWords[name]))
		}
	}
	return problems
}

func importsContract(decl *ast.GenDecl) bool {
	if decl.Tok != token.IMPORT || len(decl.Specs) != 1 {
		return false
	}
	spec, ok := decl.Specs[0].(*ast.ImportSpec)
	if !ok {
		return false
	}
	from, ok := literalText(spec.Path)
	return ok && from == contractImport
}

func lostOnTheWay(files map[string]*ast.File, at func(token.Pos) string) (problems []string, checked int, err error) {
	types, methods := map[string]ast.Expr{}, map[string]*ast.FuncDecl{}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			if function, ok := n.(*ast.FuncDecl); ok && function.Recv != nil {
				of := function.Recv.List[0].Type
				if pointer, ok := of.(*ast.StarExpr); ok {
					of = pointer.X
				}
				if name, ok := of.(*ast.Ident); ok {
					methods[name.Name] = function
				}
			}
			if spec, ok := n.(*ast.TypeSpec); ok {
				types[spec.Name.Name] = spec.Type
			}
			return true
		})
	}
	draw, ok := types[contractDraw].(*ast.FuncType)
	if !ok {
		return nil, 0, fmt.Errorf("%s has no function type %s, which says what an item takes and gives", contractPackage, contractDraw)
	}
	seen := map[string]bool{}
	var follow func(where string, kind ast.Expr)
	fields := func(where string, list *ast.FieldList) {
		for _, field := range list.List {
			if len(field.Names) == 0 {
				problems = append(problems, fmt.Sprintf("%s: %s holds a type without a name for it, which JSON doesn't keep apart", at(field.Pos()), where))
			}
			for _, name := range field.Names {
				if !name.IsExported() {
					problems = append(problems, fmt.Sprintf("%s: JSON drops %s.%s: a field of the contract starts with a capital", at(name.Pos()), where, name.Name))
				}
				follow(where+"."+name.Name, field.Type)
			}
		}
	}
	follow = func(where string, kind ast.Expr) {
		switch kind := kind.(type) {
		case *ast.Ident:
			switch own, known := types[kind.Name]; {
			case known && !seen[kind.Name]:
				seen[kind.Name] = true
				if method := methods[kind.Name]; method != nil {
					problems = append(problems, fmt.Sprintf("%s: %s has the method %s: what an item gets and gives is data alone, since JSON carries no method and a method can change what JSON writes", at(method.Pos()), kind.Name, method.Name.Name))
				}
				follow(kind.Name, own)
			case !known && !slices.Contains(carriedTypes, kind.Name):
				problems = append(problems, fmt.Sprintf("%s: %s is of type %s; the contract carries only %s, and lists and structs of them", at(kind.Pos()), where, kind.Name, strings.Join(carriedTypes, ", ")))
			}
		case *ast.ArrayType:
			follow(where, kind.Elt)
		case *ast.StructType:
			fields(where, kind.Fields)
		default:
			problems = append(problems, fmt.Sprintf("%s: %s is of a kind that JSON drops or changes; the contract carries only %s, and lists and structs of them", at(kind.Pos()), where, strings.Join(carriedTypes, ", ")))
		}
	}
	if draw.Results == nil {
		return nil, 0, fmt.Errorf("%s in %s gives nothing back", contractDraw, contractPackage)
	}
	for _, field := range slices.Concat(draw.Params.List, draw.Results.List) {
		follow(contractDraw, field.Type)
	}
	for _, given := range contractGiven {
		if types[given] == nil {
			return nil, 0, fmt.Errorf("%s has no type %s, which holds what the screen draws", contractPackage, given)
		}
		follow(given, ast.NewIdent(given))
	}
	return problems, len(seen), nil
}
