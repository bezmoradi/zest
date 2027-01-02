package tui

import (
	"bytes"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"image/color"
	"io"
	"io/fs"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	screen "github.com/bezmoradi/zest/internal/core/screen/domain"
)

const (
	defaultThemeName   = "default"
	themeSchemaVersion = 2
	ThemeFileSuffix    = ".json"
	appearanceDark     = "dark"
	appearanceLight    = "light"
	terminalColor      = "terminal"

	mostThemeText  = 100
	shownThemeText = 20
	mostThemeDepth = 8
)

//go:embed default.json
var defaultThemeFile []byte

type Theme struct {
	name         string
	appearance   string
	dark         palette
	light        palette
	fromFile     bool
	layout       screen.Layout
	conversation screen.Drawing
	changed      screen.Changed
}

type Standard struct {
	Items        []screen.Item
	Conversation screen.Drawing
}

var builtInColors = []Theme{
	{name: defaultThemeName, dark: darkPalette, light: lightPalette},
	{name: "calm", dark: calmDark, light: calmLight},
	{name: "high-contrast", dark: highContrastDark, light: highContrastLight},
}

func IsBuiltInTheme(name string) bool {
	return slices.Contains(BuiltInThemeNames(), name)
}

func BuiltInThemeNames() []string {
	names := make([]string, 0, len(builtInColors))
	for _, t := range builtInColors {
		names = append(names, t.name)
	}
	return names
}

func BuiltInTheme(name string, own Standard) (Theme, error) {
	at := slices.IndexFunc(builtInColors, func(t Theme) bool { return t.name == name })
	if at < 0 {
		return Theme{}, fmt.Errorf("%q isn't a built-in theme", name)
	}
	_, layout, err := standardLines(own.Items)
	if err != nil {
		return Theme{}, err
	}
	t := builtInColors[at]
	t.layout, t.conversation = layout, own.Conversation
	return t, nil
}

func standardLines(items []screen.Item) (screen.Wish, screen.Layout, error) {
	doc, problem := decodeTheme(defaultThemeName, defaultThemeFile)
	if problem != "" {
		return screen.Wish{}, screen.Layout{}, errors.New("the built-in theme file: " + problem)
	}
	wish := doc.wish()
	layout, err := screen.Arrange(wish, screen.Wish{}, items)
	if err != nil {
		return screen.Wish{}, screen.Layout{}, fmt.Errorf("the built-in theme file: %w", err)
	}
	return wish, layout, nil
}

func (t Theme) Name() string {
	return t.name
}

func (t Theme) Hidden() []string {
	return t.layout.Hidden
}

func (t Theme) Missing(items []screen.Item, others, off []string) []string {
	var names []string
	for _, item := range t.layout.Missing(items, others, off) {
		names = append(names, item.Name)
	}
	return names
}

func (t Theme) same(other Theme) bool {
	return reflect.DeepEqual(t, other)
}

func (t Theme) Appearance() string {
	return t.appearance
}

var (
	errOlderTheme   = fmt.Errorf("schema_version must be %d, got %s", themeSchemaVersion, rewrittenVersion)
	setThemeVersion = fmt.Sprintf("set \"schema_version\": %d in the file", themeSchemaVersion)
)

type FileError struct {
	What    string
	Path    string
	Problem string
	Own     []string
}

func (e *FileError) OwnWords() []string { return e.Own }

func (e *FileError) Error() string {
	return fmt.Sprintf("%s: %s: %s", e.What, e.Path, e.Problem)
}

func ReadTheme(dir, name string, own Standard) (Theme, error) {
	path := filepath.Join(dir, name+ThemeFileSuffix)
	fail := func(problem string) (Theme, error) {
		return Theme{}, &FileError{What: "theme " + name, Path: path, Problem: problem}
	}
	if name == "" || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return fail("not a theme name")
	}
	data, err := readFolderFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fail("not found; Zest reads themes only from this folder")
	}
	if err != nil {
		return fail(err.Error())
	}
	t, problem, err := parseTheme(name, data, own)
	if errors.Is(err, errOlderTheme) {
		return fail(err.Error() + "; Zest rewrites an older theme when its screen opens; where it can't, " + setThemeVersion)
	}
	if err != nil {
		return Theme{}, err
	}
	if problem != "" {
		return fail(problem)
	}
	return t, nil
}

func ReadSharedTheme(path string, own Standard) (Theme, []byte, error) {
	fail := func(problem string) (Theme, []byte, error) {
		return Theme{}, nil, &FileError{What: "the theme", Path: path, Problem: problem}
	}
	data, err := readFolderFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fail("not found")
	}
	if err != nil {
		return fail(err.Error())
	}
	t, problem, err := parseTheme(nameIn(data), data, own)
	if errors.Is(err, errOlderTheme) {
		return fail(err.Error() + "; " + setThemeVersion)
	}
	if err != nil {
		return Theme{}, nil, err
	}
	if problem != "" {
		return fail(problem)
	}
	return t, data, nil
}

func nameIn(data []byte) string {
	var named struct {
		Name string `json:"name"`
	}
	if unread := json.Unmarshal(data, &named) != nil; unread {
		return ""
	}
	return named.Name
}

type themeDoc struct {
	SchemaVersion *int64                `json:"schema_version"`
	Name          *string               `json:"name"`
	Appearance    *string               `json:"appearance"`
	Colors        themeColors           `json:"colors"`
	Lines         themeLines            `json:"lines"`
	Hidden        []string              `json:"hidden"`
	Marks         map[string]themeMark  `json:"marks"`
	Answers       map[string]themeText  `json:"answers"`
	Texts         map[string]themeLook  `json:"texts"`
	Order         map[string][]string   `json:"order"`
	Reports       map[string][][]string `json:"reports"`
}

type themeMark struct {
	Mark  *string `json:"mark"`
	ASCII string  `json:"ascii"`
}

type themeText struct {
	Role   *screen.Role `json:"role"`
	Bold   *bool        `json:"bold"`
	Italic *bool        `json:"italic"`
	Faint  *bool        `json:"faint"`
	Indent *int         `json:"indent"`
}

type themeLook struct {
	Role   *screen.Role `json:"role"`
	Bold   *bool        `json:"bold"`
	Italic *bool        `json:"italic"`
	Faint  *bool        `json:"faint"`
}

type themeColors struct {
	Accent    *string `json:"accent"`
	User      *string `json:"user"`
	Assistant *string `json:"assistant"`
	Command   *string `json:"command"`
	Muted     *string `json:"muted"`
	Success   *string `json:"success"`
	Warning   *string `json:"warning"`
	Error     *string `json:"error"`
	Rule      *string `json:"rule"`
}

type themeLines struct {
	Above     []themeLine  `json:"above"`
	Below     []themeLine  `json:"below"`
	LowWindow themeLowRows `json:"low_window"`
}

type themeLine struct {
	Left     []string `json:"left"`
	Center   []string `json:"center"`
	Right    []string `json:"right"`
	Rule     bool     `json:"rule"`
	GivesWay []string `json:"gives_way"`
}

type themeLowRows struct {
	Above []string `json:"above"`
	Below []string `json:"below"`
}

func parseTheme(name string, data []byte, own Standard) (Theme, string, error) {
	standard, _, err := standardLines(own.Items)
	if err != nil {
		return Theme{}, "", err
	}
	doc, problem := decodeTheme(name, data)
	if problem != "" {
		return Theme{}, problem, nil
	}
	t := Theme{name: name, appearance: *doc.Appearance, dark: darkPalette, light: lightPalette, fromFile: true}
	for _, colors := range []*palette{&t.dark, &t.light} {
		if problem := doc.Colors.paint(colors); problem != "" {
			return Theme{}, problem, nil
		}
	}
	if t.layout, err = screen.Arrange(doc.wish(), standard, own.Items); err != nil {
		return Theme{}, err.Error(), nil
	}
	marks, problem := doc.marks()
	if problem != "" {
		return Theme{}, problem, nil
	}
	t.changed = screen.Changed{Marks: marks, Answers: doc.answers(), Texts: doc.texts(), Orders: doc.orders()}
	if t.conversation, err = screen.Restyle(own.Conversation, t.changed); err != nil {
		return Theme{}, err.Error(), nil
	}
	if *doc.SchemaVersion < themeSchemaVersion {
		return Theme{}, "", errOlderTheme
	}
	return t, "", nil
}

func (d themeDoc) marks() ([]screen.Mark, string) {
	var marks []screen.Mark
	for _, name := range slices.Sorted(maps.Keys(d.Marks)) {
		mark := d.Marks[name]
		if mark.Mark == nil {
			return nil, fmt.Sprintf("marks.%s.mark is missing", name)
		}
		marks = append(marks, screen.Mark{Name: name, Text: *mark.Mark, ASCII: mark.ASCII})
	}
	return marks, ""
}

func (d themeDoc) answers() []screen.TextStyle {
	var styles []screen.TextStyle
	for _, name := range slices.Sorted(maps.Keys(d.Answers)) {
		text := d.Answers[name]
		styles = append(styles, screen.TextStyle{Text: name, Role: text.Role, Bold: text.Bold, Italic: text.Italic, Faint: text.Faint, Indent: text.Indent})
	}
	return styles
}

func (d themeDoc) texts() []screen.TextStyle {
	var styles []screen.TextStyle
	for _, name := range slices.Sorted(maps.Keys(d.Texts)) {
		text := d.Texts[name]
		styles = append(styles, screen.TextStyle{Text: name, Role: text.Role, Bold: text.Bold, Italic: text.Italic, Faint: text.Faint})
	}
	return styles
}

func (d themeDoc) orders() []screen.Order {
	var orders []screen.Order
	for _, line := range slices.Sorted(maps.Keys(d.Order)) {
		orders = append(orders, screen.Order{Line: line, Texts: d.Order[line]})
	}
	return orders
}

func (d themeDoc) reports() []screen.ReportRows {
	var reports []screen.ReportRows
	for _, report := range slices.Sorted(maps.Keys(d.Reports)) {
		reports = append(reports, screen.ReportRows{Report: report, Groups: d.Reports[report]})
	}
	return reports
}

func decodeTheme(name string, data []byte) (themeDoc, string) {
	if problem := jsonProblem(data); problem != "" {
		return themeDoc{}, problem
	}
	var doc themeDoc
	if err := json.Unmarshal(data, &doc, json.RejectUnknownMembers(true)); err != nil {
		return themeDoc{}, decodeProblem(err)
	}
	switch {
	case doc.SchemaVersion == nil:
		return themeDoc{}, fmt.Sprintf("schema_version is missing; set \"schema_version\": %d", themeSchemaVersion)
	case *doc.SchemaVersion > themeSchemaVersion || *doc.SchemaVersion < 1:
		return themeDoc{}, fmt.Sprintf("schema_version must be %d, got %d", themeSchemaVersion, *doc.SchemaVersion)
	case doc.Name == nil:
		return themeDoc{}, "name is missing"
	case *doc.Name != name:
		return themeDoc{}, fmt.Sprintf("name %q doesn't match the file name %s%s", *doc.Name, name, ThemeFileSuffix)
	case doc.Appearance == nil:
		return themeDoc{}, "appearance is missing"
	case *doc.Appearance != appearanceDark && *doc.Appearance != appearanceLight:
		return themeDoc{}, fmt.Sprintf("appearance must be %q or %q, got %q", appearanceDark, appearanceLight, *doc.Appearance)
	}
	return doc, ""
}

func jsonProblem(data []byte) string {
	in := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		token, err := in.ReadToken()
		switch {
		case errors.Is(err, io.EOF):
			return ""
		case err != nil:
			return decodeProblem(err)
		case in.StackDepth() > mostThemeDepth:
			return fmt.Sprintf("it holds lists or objects more than %d deep", mostThemeDepth)
		case token.Kind() == '"' && utf8.RuneCountInString(token.String()) > mostThemeText:
			return fmt.Sprintf("a key or a text of a theme has at most %d characters, not %q and more", mostThemeText, string([]rune(token.String())[:shownThemeText]))
		case token.Kind() == 'n' && in.StackPointer() == "":
			return "a theme is one JSON object"
		case token.Kind() == 'n':
			return dotted(in.StackPointer()) + " can't be null: leave the key out"
		}
	}
}

func (c themeColors) paint(p *palette) string {
	for _, field := range []struct {
		key   string
		value *string
		into  *color.RGBA
	}{
		{"accent", c.Accent, &p.accent},
		{"user", c.User, &p.user},
		{"assistant", c.Assistant, &p.assistant},
		{"command", c.Command, &p.command},
		{"muted", c.Muted, &p.muted},
		{"success", c.Success, &p.success},
		{"warning", c.Warning, &p.warning},
		{"error", c.Error, &p.danger},
		{"rule", c.Rule, &p.rule},
	} {
		if field.value == nil {
			continue
		}
		if *field.value == terminalColor {
			*field.into = ownOfTerminal
			continue
		}
		rgba, ok := parseHex(*field.value)
		if !ok {
			return fmt.Sprintf("colors.%s must be #RGB or #RRGGBB, or %q for the terminal's own color, got %q", field.key, terminalColor, *field.value)
		}
		*field.into = rgba
	}
	return ""
}

func (d themeDoc) wish() screen.Wish {
	return screen.Wish{
		Above:    linesIn(d.Lines.Above),
		Below:    linesIn(d.Lines.Below),
		LowAbove: stepsIn(d.Lines.LowWindow.Above),
		LowBelow: stepsIn(d.Lines.LowWindow.Below),
		Hidden:   d.Hidden,
		Reports:  d.reports(),
	}
}

func linesIn(written []themeLine) []screen.Line {
	if written == nil {
		return nil
	}
	lines := make([]screen.Line, 0, len(written))
	for _, l := range written {
		lines = append(lines, screen.Line{Left: l.Left, Center: l.Center, Right: l.Right, Rule: l.Rule, GivesWay: stepsIn(l.GivesWay)})
	}
	return lines
}

func stepsIn(written []string) []screen.Step {
	if written == nil {
		return nil
	}
	steps := make([]screen.Step, 0, len(written))
	for _, step := range written {
		item, form, _ := strings.Cut(step, ":")
		if form == "" {
			item = step
		}
		steps = append(steps, screen.Step{Item: item, Form: form})
	}
	return steps
}

func decodeProblem(err error) string {
	if serr, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
		if errors.Is(serr.Err, jsontext.ErrDuplicateName) {
			return fmt.Sprintf("duplicate key %q", dotted(serr.JSONPointer))
		}
		if errors.Is(serr.Err, io.ErrUnexpectedEOF) {
			return "it isn't valid JSON: it ends too early"
		}
		return fmt.Sprintf("it isn't valid JSON at byte %d", serr.ByteOffset+1)
	}
	if serr, ok := errors.AsType[*json.SemanticError](err); ok {
		key := dotted(serr.JSONPointer)
		switch {
		case errors.Is(serr.Err, json.ErrUnknownName):
			return fmt.Sprintf("unknown key %q; %s", key, knownBeside(serr.JSONPointer))
		case key == "":
			return "a theme is one JSON object"
		default:
			return fmt.Sprintf("%s has the wrong type: it must be %s", key, jsonKind(serr.GoType))
		}
	}
	return "it isn't valid JSON: " + err.Error()
}

func jsonKind(held reflect.Type) string {
	for held.Kind() == reflect.Pointer {
		held = held.Elem()
	}
	switch held.Kind() {
	case reflect.String:
		return "text in quotes"
	case reflect.Bool:
		return "true or false"
	case reflect.Slice:
		return "a list in [ ]"
	case reflect.Struct, reflect.Map:
		return "an object in { }"
	}
	return "a whole number"
}

func knownBeside(key jsontext.Pointer) string {
	switch path := slices.Collect(key.Tokens()); {
	case len(path) == 1:
		return "a theme holds only schema_version, name, appearance, colors, marks, answers, texts, order, lines, reports and hidden"
	case path[0] == "colors":
		return "colors holds only accent, user, assistant, command, muted, success, warning, error and rule"
	case path[0] == "marks":
		return "a mark holds only mark and ascii"
	case path[0] == "answers":
		return "a text of an answer holds only role, bold, italic, faint and indent"
	case path[0] == "texts":
		return "a text of the screen holds only role, bold, italic and faint"
	case len(path) == 2:
		return "lines holds only above, below and low_window"
	case path[1] == "low_window":
		return "low_window holds only above and below"
	}
	return "a line holds only left, center, right, rule and gives_way"
}

func dotted(p jsontext.Pointer) string {
	var path strings.Builder
	for token := range p.Tokens() {
		if _, err := strconv.Atoi(token); err == nil {
			path.WriteString("[" + token + "]")
			continue
		}
		if path.Len() > 0 {
			path.WriteByte('.')
		}
		path.WriteString(token)
	}
	return path.String()
}

func parseHex(s string) (color.RGBA, bool) {
	digits, ok := strings.CutPrefix(s, "#")
	if !ok || (len(digits) != 3 && len(digits) != 6) {
		return color.RGBA{}, false
	}
	values := make([]uint8, 0, len(digits))
	for _, r := range digits {
		v, ok := hexValue(r)
		if !ok {
			return color.RGBA{}, false
		}
		values = append(values, v)
	}
	if len(values) == 3 {
		return color.RGBA{R: values[0] * 17, G: values[1] * 17, B: values[2] * 17, A: 0xff}, true
	}
	return color.RGBA{R: values[0]<<4 | values[1], G: values[2]<<4 | values[3], B: values[4]<<4 | values[5], A: 0xff}, true
}

func hexValue(r rune) (uint8, bool) {
	switch {
	case r >= '0' && r <= '9':
		return uint8(r - '0'), true
	case r >= 'a' && r <= 'f':
		return uint8(r-'a') + 10, true
	case r >= 'A' && r <= 'F':
		return uint8(r-'A') + 10, true
	}
	return 0, false
}

func mustHex(s string) color.RGBA {
	rgba, ok := parseHex(s)
	if !ok {
		panic("tui: bad built-in color " + s)
	}
	return rgba
}
