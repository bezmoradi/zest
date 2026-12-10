package configs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"

	toml "github.com/pelletier/go-toml/v2"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	UserFileName       = "config.toml"
	UserSchemaVersion  = 1
	maxUserFileBytes   = 1 << 20
	newUserFileMode    = 0o600
	maxCompactAtTokens = 100_000_000
)

type User struct {
	Allow           []permission.Entry
	CompactAtTokens int
	Theme           string
}

func (u User) Allowlist() permission.Allowlist {
	return permission.Allowlist{Entries: append([]permission.Entry(nil), u.Allow...)}
}

func (p Paths) UserConfig() string { return filepath.Join(p.Config, UserFileName) }

type UserConfigError struct {
	Path    string
	Problem string
}

func (e *UserConfigError) Error() string {
	return fmt.Sprintf("config %s: %s", e.Path, e.Problem)
}

func userError(path, format string, args ...any) error {
	return &UserConfigError{Path: path, Problem: fmt.Sprintf(format, args...)}
}

func LoadUser(path string) (User, error) {
	data, err := readUserFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return User{}, nil
	}
	if err != nil {
		return User{}, userError(path, "%v", err)
	}
	return DecodeUser(path, data)
}

func readUserFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxUserFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxUserFileBytes {
		return nil, errors.New("larger than 1 MiB")
	}
	return data, nil
}

func DecodeUser(path string, data []byte) (User, error) {
	doc, err := decodeDoc(path, data)
	if err != nil {
		return User{}, err
	}
	return validateUser(path, doc)
}

func decodeDoc(path string, data []byte) (map[string]any, error) {
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		if de, ok := errors.AsType[*toml.DecodeError](err); ok {
			row, col := de.Position()
			return nil, userError(path, "line %d, column %d: %s", row, col, de.Error())
		}
		return nil, userError(path, "%v", err)
	}
	return doc, nil
}

func validateUser(path string, doc map[string]any) (User, error) {
	if len(doc) == 0 {
		return User{}, nil
	}
	if key, ok := unknownKey(doc, "schema_version", "context", "permissions", "ui"); ok {
		return User{}, userError(path, "unknown key %q; this version of Zest accepts only schema_version, [context] compact_at_tokens, [permissions] allow and [ui] theme", key)
	}
	version, ok := doc["schema_version"]
	if !ok {
		return User{}, userError(path, "schema_version is missing; set schema_version = %d", UserSchemaVersion)
	}
	if v, isInt := version.(int64); !isInt || v != UserSchemaVersion {
		return User{}, userError(path, "schema_version must be %d, got %v", UserSchemaVersion, version)
	}
	compactAt, err := decodeContext(path, doc)
	if err != nil {
		return User{}, err
	}
	theme, err := decodeUI(path, doc)
	if err != nil {
		return User{}, err
	}
	raw, ok := doc["permissions"]
	if !ok {
		return User{CompactAtTokens: compactAt, Theme: theme}, nil
	}
	perms, ok := raw.(map[string]any)
	if !ok {
		return User{}, userError(path, "permissions must be a table")
	}
	if key, ok := unknownKey(perms, "allow"); ok {
		return User{}, userError(path, "unknown key %q in [permissions]; only allow is accepted", key)
	}
	rawAllow, ok := perms["allow"]
	if !ok {
		return User{CompactAtTokens: compactAt, Theme: theme}, nil
	}
	list, ok := rawAllow.([]any)
	if !ok {
		return User{}, userError(path, "permissions.allow must be an array of entries")
	}
	user := User{Allow: make([]permission.Entry, 0, len(list)), CompactAtTokens: compactAt, Theme: theme}
	for i, item := range list {
		entry, err := decodeEntry(item)
		if err != nil {
			return User{}, userError(path, "permissions.allow entry %d: %v", i+1, err)
		}
		user.Allow = append(user.Allow, entry)
	}
	return user, nil
}

func decodeContext(path string, doc map[string]any) (int, error) {
	raw, ok := doc["context"]
	if !ok {
		return 0, nil
	}
	table, ok := raw.(map[string]any)
	if !ok {
		return 0, userError(path, "context must be a table")
	}
	if key, ok := unknownKey(table, "compact_at_tokens"); ok {
		return 0, userError(path, "unknown key %q in [context]; only compact_at_tokens is accepted", key)
	}
	value, ok := table["compact_at_tokens"]
	if !ok {
		return 0, nil
	}
	n, isInt := value.(int64)
	if !isInt || n < MinCompactAtTokens || n > maxCompactAtTokens {
		return 0, userError(path, "context.compact_at_tokens must be a whole number of tokens from %d to %d, got %v", MinCompactAtTokens, maxCompactAtTokens, value)
	}
	return int(n), nil
}

func decodeUI(path string, doc map[string]any) (string, error) {
	raw, ok := doc["ui"]
	if !ok {
		return "", nil
	}
	table, ok := raw.(map[string]any)
	if !ok {
		return "", userError(path, "ui must be a table")
	}
	if key, ok := unknownKey(table, "theme"); ok {
		return "", userError(path, "unknown key %q in [ui]; only theme is accepted", key)
	}
	value, ok := table["theme"]
	if !ok {
		return "", nil
	}
	name, isString := value.(string)
	if !isString || !ValidThemeName(name) {
		return "", userError(path, "ui.theme must be a theme name of 1 to 64 lowercase letters, digits and hyphens, starting with a letter or digit, got %v", value)
	}
	return name, nil
}

func ValidThemeName(name string) bool {
	if name == "" || len(name) > 64 || name[0] == '-' {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

func unknownKey(table map[string]any, allowed ...string) (string, bool) {
	keys := make([]string, 0, len(table))
	for k := range table {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !slices.Contains(allowed, k) {
			return k, true
		}
	}
	return "", false
}

func decodeEntry(item any) (permission.Entry, error) {
	switch v := item.(type) {
	case []any:
		words, err := decodeWords(v)
		if err != nil {
			return permission.Entry{}, err
		}
		entry := permission.ExactEntry(words...)
		return entry, entry.Validate()
	case map[string]any:
		if key, ok := unknownKey(v, "prefix"); ok {
			return permission.Entry{}, fmt.Errorf("unknown key %q; a table entry holds only prefix", key)
		}
		raw, ok := v["prefix"]
		if !ok {
			return permission.Entry{}, errors.New("a table entry needs prefix")
		}
		list, ok := raw.([]any)
		if !ok {
			return permission.Entry{}, errors.New("prefix must be an array of words")
		}
		words, err := decodeWords(list)
		if err != nil {
			return permission.Entry{}, err
		}
		entry := permission.PrefixEntry(words...)
		return entry, entry.Validate()
	}
	return permission.Entry{}, errors.New(`an entry is an array of words, such as ["git", "status"], or { prefix = ["ls"] }`)
}

func decodeWords(list []any) ([]string, error) {
	words := make([]string, 0, len(list))
	for i, item := range list {
		w, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("word %d must be a string", i+1)
		}
		words = append(words, w)
	}
	return words, nil
}
