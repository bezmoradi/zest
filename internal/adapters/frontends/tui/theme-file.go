package tui

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"image/color"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	DefaultThemeName   = "default"
	ThemeSchemaVersion = 1
	ThemeFileSuffix    = ".json"
	maxThemeBytes      = 64 << 10
	appearanceDark     = "dark"
	appearanceLight    = "light"
)

type Theme struct {
	name       string
	appearance string
	dark       palette
	light      palette
}

var builtInThemes = []Theme{
	{name: DefaultThemeName, dark: darkPalette, light: lightPalette},
	{name: "calm", dark: calmDark, light: calmLight},
	{name: "high-contrast", dark: highContrastDark, light: highContrastLight},
}

func DefaultTheme() Theme {
	return builtInThemes[0]
}

func BuiltInTheme(name string) (Theme, bool) {
	for _, t := range builtInThemes {
		if t.name == name {
			return t, true
		}
	}
	return Theme{}, false
}

func BuiltInThemeNames() []string {
	names := make([]string, 0, len(builtInThemes))
	for _, t := range builtInThemes {
		names = append(names, t.name)
	}
	return names
}

func (t Theme) Name() string {
	if t.name == "" {
		return DefaultThemeName
	}
	return t.name
}

func (t Theme) Appearance() string {
	return t.appearance
}

type FileError struct {
	What    string
	Path    string
	Problem string
}

func (e *FileError) Error() string {
	return fmt.Sprintf("%s: %s: %s", e.What, e.Path, e.Problem)
}

func ReadTheme(dir, name string) (Theme, error) {
	path := filepath.Join(dir, name+ThemeFileSuffix)
	fail := func(problem string) (Theme, error) {
		return Theme{}, &FileError{What: "theme " + name, Path: path, Problem: problem}
	}
	if name == "" || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return fail("not a theme name")
	}
	data, problem := readThemeFile(path)
	if problem != "" {
		return fail(problem)
	}
	t, problem := parseTheme(name, data)
	if problem != "" {
		return fail(problem)
	}
	return t, nil
}

const onlyRegularThemes = "; Zest reads only regular theme files"

func readThemeFile(path string) (data []byte, problem string) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "not found; Zest reads themes only from this folder"
	}
	if err != nil {
		return nil, err.Error()
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return nil, "it is a symbolic link" + onlyRegularThemes
	}
	if !info.Mode().IsRegular() {
		return nil, "it is not a regular file" + onlyRegularThemes
	}
	if info.Size() > maxThemeBytes {
		return nil, "it is larger than 64 KiB"
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err.Error()
	}
	defer func() {
		if err := f.Close(); err != nil && problem == "" {
			data, problem = nil, "closing it failed: "+err.Error()
		}
	}()
	opened, err := f.Stat()
	if err != nil {
		return nil, err.Error()
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, "it is not a regular file" + onlyRegularThemes
	}
	read, err := io.ReadAll(io.LimitReader(f, maxThemeBytes+1))
	if err != nil {
		return nil, err.Error()
	}
	if len(read) > maxThemeBytes {
		return nil, "it is larger than 64 KiB"
	}
	return read, ""
}

type themeDoc struct {
	SchemaVersion *int64       `json:"schema_version"`
	Name          *string      `json:"name"`
	Appearance    *string      `json:"appearance"`
	Colors        *themeColors `json:"colors"`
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

func parseTheme(name string, data []byte) (Theme, string) {
	var raw jsontext.Value
	if err := json.Unmarshal(data, &raw); err != nil {
		return Theme{}, decodeProblem(err)
	}
	var doc themeDoc
	if err := json.Unmarshal(data, &doc, json.RejectUnknownMembers(true)); err != nil {
		return Theme{}, decodeProblem(err)
	}
	switch {
	case doc.SchemaVersion == nil:
		return Theme{}, fmt.Sprintf("schema_version is missing; set \"schema_version\": %d", ThemeSchemaVersion)
	case *doc.SchemaVersion != ThemeSchemaVersion:
		return Theme{}, fmt.Sprintf("schema_version must be %d, got %d", ThemeSchemaVersion, *doc.SchemaVersion)
	case doc.Name == nil:
		return Theme{}, "name is missing"
	case *doc.Name != name:
		return Theme{}, fmt.Sprintf("name %q doesn't match the file name %s%s", *doc.Name, name, ThemeFileSuffix)
	case doc.Appearance == nil:
		return Theme{}, "appearance is missing"
	case *doc.Appearance != appearanceDark && *doc.Appearance != appearanceLight:
		return Theme{}, fmt.Sprintf("appearance must be %q or %q, got %q", appearanceDark, appearanceLight, *doc.Appearance)
	case doc.Colors == nil:
		return Theme{}, "colors is missing"
	}
	c := doc.Colors
	var p palette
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
			return Theme{}, fmt.Sprintf("colors.%s is missing", field.key)
		}
		rgba, ok := parseHex(*field.value)
		if !ok {
			return Theme{}, fmt.Sprintf("colors.%s must be #RGB or #RRGGBB, got %q", field.key, *field.value)
		}
		*field.into = rgba
	}
	return Theme{name: name, appearance: *doc.Appearance, dark: p, light: p}, ""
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
			return fmt.Sprintf("unknown key %q; a theme holds only schema_version, name, appearance and colors", key)
		case key == "":
			return "a theme is one JSON object"
		default:
			return fmt.Sprintf("%s has the wrong type", key)
		}
	}
	return "it isn't valid JSON: " + err.Error()
}

func dotted(p jsontext.Pointer) string {
	var parts []string
	for token := range p.Tokens() {
		parts = append(parts, token)
	}
	return strings.Join(parts, ".")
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
