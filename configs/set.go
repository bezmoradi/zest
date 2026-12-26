package configs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2/unstable"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type valueKind int

const (
	kindText valueKind = iota
	kindWhole
	kindDollars
	kindBool
)

var valueKinds = map[string]valueKind{
	"model.max_output_tokens":    kindWhole,
	"agent.max_turns":            kindWhole,
	"agent.max_tool_calls":       kindWhole,
	RunCostKey:                   kindDollars,
	BuilderKey:                   kindBool,
	AutopilotKey:                 kindBool,
	ReadOnlyKey:                  kindBool,
	"shell.timeout_seconds":      kindWhole,
	"shell.max_output_bytes":     kindWhole,
	"context.compact_at_tokens":  kindWhole,
	"sessions.retention_days":    kindWhole,
	"updates.check":              kindBool,
	telemetryContentKey:          kindBool,
	"web.enabled":                kindBool,
	"shell.watch_notice_seconds": kindWhole,
	"shell.watch_repeat_seconds": kindWhole,
	"read.max_lines":             kindWhole,
	"read.max_line_chars":        kindWhole,
	"ui.suggestions":             kindBool,
	"ui.highlight_code":          kindBool,
	"ui.paste_chip_lines":        kindWhole,
	"ui.paste_chip_chars":        kindWhole,
	"ui.prompt_history":          kindWhole,
	"ui.resumed_messages":        kindWhole,
}

const providerRetriesKey = "max_retries"

var keyChoices = map[string][]string{
	"shell.runner":       {RunnerLocal, RunnerContainer},
	"context.compaction": {CompactionAuto, CompactionOff},
	"ui.notify":          {NotifyAuto, NotifyBell, NotifyOff},
	"ui.settings_scope":  {ScopeAsk, ScopeSession, ScopeDefault},
	"ui.verbosity":       {VerbosityMinimal, VerbosityNormal, VerbosityVerbose},
	"ui.context_usage":   {ContextUsageAuto, ContextUsageAlways, ContextUsageOff},
}

func KeyChoices(src Sources, key string) []string {
	if kindOf(key) == kindBool {
		return []string{"true", "false"}
	}
	if key == ProviderNameKey {
		return sortedKeys(src.Providers)
	}
	if rest, ok := strings.CutPrefix(key, providerPrefix); ok && src.KeySources != nil {
		if provider, ok := strings.CutSuffix(rest, ".key_source"); ok {
			return src.KeySources(provider)
		}
	}
	return slices.Clone(keyChoices[key])
}

func kindOf(key string) valueKind {
	if rest, ok := strings.CutPrefix(key, providerPrefix); ok && strings.HasSuffix(rest, "."+providerRetriesKey) {
		return kindWhole
	}
	return valueKinds[key]
}

const (
	schemaKey     = "schema_version"
	allowKey      = "permissions.allow"
	denyKey       = "permissions.deny"
	askKey        = "permissions.ask"
	allowMCPKey   = permission.MCPAllowKey
	allowExtKey   = permission.ExtensionAllowKey
	mcpServersKey = "mcp.servers"
	RunCostKey    = "agent.max_run_cost_usd"
	BuilderKey    = "agent.builder"
	AutopilotKey  = "agent.autopilot"
	ReadOnlyKey   = "agent.read_only"
	commandsKey   = "ui.commands_key"
)

type KeyError struct{ Problem string }

func (e *KeyError) Error() string { return e.Problem }

type ValueError struct{ Problem string }

func (e *ValueError) Error() string { return e.Problem }

type EditError struct {
	Path    string
	Problem string
}

func (e *EditError) Error() string {
	return fmt.Sprintf("%s in %s, which zest can't change safely; edit it by hand", e.Problem, e.Path)
}

type Change struct {
	Path    string
	Literal string
	Wrote   bool
}

func SettableKeys(src Sources) []string {
	names := []string{DefaultProvider}
	for _, name := range sortedKeys(src.Providers) {
		if name != DefaultProvider {
			names = append(names, name)
		}
	}
	var keys []string
	for _, name := range names {
		for _, s := range (Config{Provider: name}).Settings() {
			if _, list := listKinds[s.Key]; list || slices.Contains(keys, s.Key) {
				continue
			}
			at := len(keys)
			if strings.HasPrefix(s.Key, providerPrefix) {
				at = lastProviderKey(keys) + 1
			}
			keys = slices.Insert(keys, at, s.Key)
		}
	}
	return keys
}

const (
	providerPrefix  = "provider."
	ProviderNameKey = "provider.name"
)

func lastProviderKey(keys []string) int {
	last := len(keys) - 1
	for i, k := range keys {
		if strings.HasPrefix(k, providerPrefix) {
			last = i
		}
	}
	return last
}

func ValidRunCost(dollars string) bool {
	_, err := ParseRunCost(dollars)
	return err == nil
}

func ParseRunCost(dollars string) (int64, error) {
	literal, want, err := parseValue(RunCostKey, dollars)
	if err != nil {
		return 0, err
	}
	micro, problem := runCostMicroUSD(dollarAmount(want), literal)
	if problem != "" {
		return 0, &ValueError{Problem: problem + "; nothing was written"}
	}
	return micro, nil
}

const (
	setCommand   = "set"
	getCommand   = "get"
	unsetCommand = "unset"
)

func SetValue(ctx context.Context, src Sources, key, value string) (Change, error) {
	if err := checkKey(src, key, setCommand); err != nil {
		return Change{}, err
	}
	literal, want, err := parseValue(key, value)
	if err != nil {
		return Change{}, err
	}
	return edit(ctx, src, key, &literal, want)
}

func UnsetValue(ctx context.Context, src Sources, key string) (Change, error) {
	if err := checkKey(src, key, unsetCommand); err != nil {
		return Change{}, err
	}
	return edit(ctx, src, key, nil, nil)
}

func GetValue(src Sources, key string) (Setting, error) {
	if err := checkKey(src, key, getCommand); err != nil {
		return Setting{}, err
	}
	cfg, err := Load(src)
	if err != nil {
		return Setting{}, err
	}
	if rest, ok := strings.CutPrefix(key, providerPrefix); ok {
		if name, _, found := strings.Cut(rest, "."); found && name != cfg.Provider {
			if cfg, err = cfg.WithProvider(src, name); err != nil {
				return Setting{}, err
			}
		}
	}
	for _, s := range cfg.Settings() {
		if s.Key == key {
			return s, nil
		}
	}
	return Setting{}, fmt.Errorf("%s is settable but missing from the effective config", key)
}

var listKinds = map[string]string{
	allowKey:            "a list",
	denyKey:             "a list",
	askKey:              "a list",
	toolsKey:            "a list of tables",
	hooksKey:            "a list of tables",
	allowMCPKey:         "a list of tables",
	allowExtKey:         "a list of tables",
	mcpServersKey:       "a table of servers",
	TelemetryHeadersKey: "a table of secret header values",
	extensionsKey:       "a list of tables",
}

func refusal(key, command string) (string, bool) {
	if key == schemaKey {
		switch command {
		case getCommand:
			return "schema_version is the config file's format version, which Zest writes itself; zest config get prints a setting, such as model.id", true
		case unsetCommand:
			return "schema_version is the config file's format version, which Zest writes itself; zest config unset doesn't remove it", true
		}
		return "schema_version is the config file's format version, which Zest writes itself; zest config set doesn't change it", true
	}
	kind, ok := listKinds[key]
	if !ok {
		return "", false
	}
	hint := "zest config add and zest config remove change it"
	switch {
	case command == getCommand && key == TelemetryHeadersKey:
		hint = "zest config show prints its header names, never their values"
	case command == getCommand:
		hint = "zest config show prints it"
	case key == TelemetryHeadersKey:
		hint = "edit the file by hand, so no value lands in your shell history"
	case key == extensionsKey:
		hint = extensionsHint
	case slices.Contains(patternKeys, key):
		hint = "zest permissions add and remove, or zest config add and remove, change it"
	}
	return key + " is " + kind + ": " + hint, true
}

func checkKey(src Sources, key, command string) error {
	if problem, refused := refusal(key, command); refused {
		return &KeyError{Problem: problem}
	}
	keys := SettableKeys(src)
	if slices.Contains(keys, key) {
		return nil
	}
	return unknownKeyError(src, key, command)
}

func unknownKeyError(src Sources, key, command string) error {
	keys := SettableKeys(src)
	if command == addCommand || command == removeCommand {
		keys = ListKeys()
	}
	for _, k := range slices.Concat([]string{schemaKey}, slices.Sorted(maps.Keys(listKinds)), SettableKeys(src)) {
		if strings.EqualFold(k, key) {
			return &KeyError{Problem: fmt.Sprintf("unknown key %q; keys are case-sensitive: did you mean %q?", key, k)}
		}
	}
	if near, ok := conversation.Closest(key, keys); ok {
		return &KeyError{Problem: fmt.Sprintf("unknown key %q; did you mean %q? zest config show lists every key", key, near)}
	}
	if same, ok := sameLastPart(src, key, keys); ok {
		return &KeyError{Problem: fmt.Sprintf("unknown key %q; did you mean %q? zest config show lists every key", key, same)}
	}
	return &KeyError{Problem: fmt.Sprintf("unknown key %q; zest config show lists every key", key)}
}

func sameLastPart(src Sources, key string, keys []string) (string, bool) {
	var same []string
	for _, k := range keys {
		if k != ProviderNameKey && lastPart(k) == lastPart(key) {
			same = append(same, k)
		}
	}
	if len(same) > 1 {
		cfg, err := Load(src)
		if err != nil {
			return "", false
		}
		same = slices.DeleteFunc(same, func(k string) bool {
			return strings.HasPrefix(k, providerPrefix) && !strings.HasPrefix(k, providerPrefix+cfg.Provider+".")
		})
	}
	if len(same) != 1 {
		return "", false
	}
	return same[0], true
}

func lastPart(key string) string {
	return key[strings.LastIndex(key, ".")+1:]
}

func parseValue(key, value string) (string, any, error) {
	refuse := func(what string) error {
		return &ValueError{Problem: fmt.Sprintf("%s takes %s, got %q; nothing was written", key, what, value)}
	}
	switch kindOf(key) {
	case kindWhole:
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return "", nil, refuse("a whole number")
		}
		return strconv.FormatInt(n, 10), n, nil
	case kindDollars:
		if n, err := strconv.ParseInt(value, 10, 64); err == nil {
			return strconv.FormatInt(n, 10), n, nil
		}
		f, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "", nil, refuse("a number of dollars")
		}
		if f == math.Trunc(f) && math.Abs(f) < 1<<53 {
			return strconv.FormatInt(int64(f), 10), int64(f), nil
		}
		return strconv.FormatFloat(f, 'f', -1, 64), f, nil
	case kindBool:
		if value != "true" && value != "false" {
			return "", nil, refuse("true or false")
		}
		return value, value == "true", nil
	}
	if !utf8.ValidString(value) {
		return "", nil, refuse("UTF-8 text")
	}
	return Quote(value), value, nil
}

func edit(ctx context.Context, src Sources, key string, literal *string, want any) (_ Change, err error) {
	paths, err := Locate(src)
	if err != nil {
		return Change{}, err
	}
	path := paths.UserConfig()
	change := Change{Path: path}
	if literal != nil {
		change.Literal = *literal
	}
	target, err := resolveTarget(path)
	if err != nil {
		return Change{}, err
	}
	unlock, err := lockFile(ctx, target)
	if err != nil {
		return Change{}, err
	}
	defer func() {
		if uerr := unlock(); uerr != nil {
			err = errors.Join(err, uerr)
		}
	}()
	mode, data, err := currentFile(target)
	if err != nil {
		return Change{}, err
	}
	if data == nil && literal == nil {
		return change, nil
	}
	parts := strings.Split(key, ".")
	updated, err := candidate(path, data, parts, literal)
	if err != nil {
		return Change{}, err
	}
	_, broken := loadable(src, paths, path, data)
	wasLoadable := broken == nil
	if err := holds(src, paths, path, updated, parts, want, wasLoadable); err != nil {
		return Change{}, fmt.Errorf("%w; nothing was written", err)
	}
	if bytes.Equal(updated, data) {
		return change, nil
	}
	if err := writeAtomic(target, updated, mode); err != nil {
		return Change{}, err
	}
	change.Wrote = true
	written, err := readUserFile(path)
	if err != nil {
		return Change{}, fmt.Errorf("reading %s again: %w", path, err)
	}
	if err := holds(src, paths, path, written, parts, want, wasLoadable); err != nil {
		return Change{}, fmt.Errorf("%s changed after it was written: %w", path, err)
	}
	return change, nil
}

func candidate(path string, data []byte, parts []string, literal *string) ([]byte, error) {
	if data == nil {
		return newFileWith(nil, parts, *literal), nil
	}
	doc, err := decodeDoc(path, data)
	if err != nil {
		return nil, err
	}
	if len(doc) == 0 && literal != nil {
		return newFileWith(data, parts, *literal), nil
	}
	updated, err := editValue(data, parts, literal)
	if ee, ok := errors.AsType[*EditError](err); ok {
		ee.Path = path
	}
	return updated, err
}

func loadable(src Sources, paths Paths, path string, data []byte) (Config, error) {
	user, err := DecodeUser(path, data)
	if err != nil {
		return Config{}, err
	}
	user.Found = true
	return settle(src, paths, user)
}

func holds(src Sources, paths Paths, path string, data []byte, parts []string, want any, wasLoadable bool) error {
	doc, err := decodeDoc(path, data)
	if err != nil {
		return err
	}
	cfg, problem := loadable(src, paths, path, data)
	if problem != nil {
		if wasLoadable {
			return problem
		}
		if cfg, err = alone(src, paths, path, doc, parts); err != nil {
			return err
		}
	}
	if src.Startable != nil {
		if refused := src.Startable(strings.Join(parts, "."), wasLoadable, cfg); refused != nil {
			return &ValueError{Problem: refused.Error()}
		}
	}
	got, ok := lookup(doc, parts)
	if want == nil && !ok {
		return nil
	}
	if want == nil || !ok || got != want {
		return fmt.Errorf("the file wouldn't hold exactly the new value of %s", strings.Join(parts, "."))
	}
	return nil
}

func alone(src Sources, paths Paths, path string, doc map[string]any, parts []string) (Config, error) {
	keys := [][]string{parts}
	provider := strings.Split(ProviderNameKey, ".")
	if name, ok := lookup(doc, provider); ok {
		if text, isText := name.(string); isText && src.Providers[text] != nil {
			keys = append(keys, provider)
		}
	}
	return holding(src, paths, path, doc, keys)
}

func LoadProviderAndModel(src Sources) (Config, error) {
	paths, err := Locate(src)
	if err != nil {
		return Config{}, err
	}
	path := paths.UserConfig()
	data, err := readUserFile(path)
	if err != nil {
		return Config{}, userError(path, "%v", err)
	}
	doc, err := decodeDoc(path, data)
	if err != nil {
		return Config{}, err
	}
	provider := strings.Split(ProviderNameKey, ".")
	keys := [][]string{provider, {"model", "id"}}
	if name, ok := lookup(doc, provider); ok {
		if text, isText := name.(string); isText {
			keySource := []string{"provider", text, "key_source"}
			if source, set := lookup(doc, keySource); set && slices.ContainsFunc(src.KeySources(text), func(known string) bool { return known == source }) {
				keys = append(keys, keySource)
			}
		}
	}
	return holding(src, paths, path, doc, keys)
}

func holding(src Sources, paths Paths, path string, doc map[string]any, keys [][]string) (Config, error) {
	only := map[string]any{}
	if version, ok := doc[schemaKey]; ok {
		only[schemaKey] = version
	}
	for _, key := range keys {
		if value, ok := lookup(doc, key); ok {
			place(only, key, value)
		}
	}
	user, err := validateUser(path, only)
	if err != nil {
		return Config{}, err
	}
	return settle(src, paths, user)
}

func place(doc map[string]any, parts []string, value any) {
	for _, name := range parts[:len(parts)-1] {
		table, ok := doc[name].(map[string]any)
		if !ok {
			table = map[string]any{}
			doc[name] = table
		}
		doc = table
	}
	doc[parts[len(parts)-1]] = value
}

func lookup(doc map[string]any, parts []string) (any, bool) {
	var node any = doc
	for _, p := range parts {
		table, ok := node.(map[string]any)
		if !ok {
			return nil, false
		}
		if node, ok = table[p]; !ok {
			return nil, false
		}
	}
	return node, true
}

func newFileWith(data []byte, parts []string, literal string) []byte {
	block := fmt.Sprintf("schema_version = %d\n\n[%s]\n%s = %s\n", UserSchemaVersion, strings.Join(parts[:len(parts)-1], "."), parts[len(parts)-1], literal)
	return appendBlock(data, []byte(block))
}

type valueSite struct {
	found      bool
	valueStart int
	valueEnd   int
	lineStart  int
	lineEnd    int
	hasTable   bool
	tableEnd   int
}

func editValue(data []byte, parts []string, literal *string) ([]byte, error) {
	table := parts[:len(parts)-1]
	site, err := locateValue(data, parts)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	switch {
	case site.found && literal == nil:
		b.Write(data[:site.lineStart])
		b.Write(data[site.lineEnd:])
	case site.found:
		b.Write(data[:site.valueStart])
		b.WriteString(*literal)
		b.Write(data[site.valueEnd:])
	case literal == nil:
		return data, nil
	case site.hasTable:
		b.Write(data[:site.tableEnd])
		if site.tableEnd > 0 && data[site.tableEnd-1] != '\n' {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%s = %s\n", parts[len(parts)-1], *literal)
		b.Write(data[site.tableEnd:])
	default:
		return appendBlock(data, fmt.Appendf(nil, "\n[%s]\n%s = %s\n", strings.Join(table, "."), parts[len(parts)-1], *literal)), nil
	}
	return b.Bytes(), nil
}

func locateValue(data []byte, parts []string) (valueSite, error) {
	var site valueSite
	key := strings.Join(parts, ".")
	table := parts[:len(parts)-1]
	header := "[" + strings.Join(table, ".") + "]"
	p := unstable.Parser{}
	p.Reset(data)
	var current []string
	for p.NextExpression() {
		expr := p.Expression()
		switch expr.Kind {
		case unstable.Table:
			current = keyParts(expr.Key())
			if slices.Equal(current, table) {
				site.hasTable = true
				site.tableEnd = lineEnd(data, keyEnd(expr.Key()))
			}
		case unstable.ArrayTable:
			current = append(keyParts(expr.Key()), "[]")
		case unstable.KeyValue:
			own := keyParts(expr.Key())
			full := append(slices.Clone(current), own...)
			end := int(expr.Raw.Offset + expr.Raw.Length)
			switch {
			case slices.Equal(full, parts):
				if len(own) > 1 {
					return site, &EditError{Problem: key + " is written as a dotted key"}
				}
				value := expr.Value()
				switch value.Kind {
				case unstable.String, unstable.Integer, unstable.Float, unstable.Bool:
				default:
					return site, &EditError{Problem: key + " doesn't hold a single value"}
				}
				site.found = true
				site.valueStart = int(value.Raw.Offset)
				site.valueEnd = site.valueStart + int(value.Raw.Length)
				site.lineStart = bytes.LastIndexByte(data[:expr.Raw.Offset], '\n') + 1
				site.lineEnd = lineEnd(data, end)
			case len(full) < len(parts) && slices.Equal(full, parts[:len(full)]):
				if expr.Value().Kind == unstable.InlineTable {
					return site, &EditError{Problem: key + " is inside an inline table"}
				}
				return site, &EditError{Problem: strings.Join(full, ".") + " isn't a table"}
			case len(current) < len(table) && len(full) > len(table) && slices.Equal(full[:len(table)], table):
				return site, &EditError{Problem: "the " + header + " table is written with dotted keys"}
			}
			if slices.Equal(current, table) {
				site.tableEnd = lineEnd(data, end)
			}
		}
	}
	if err := p.Error(); err != nil {
		return site, err
	}
	return site, nil
}

func keyEnd(it unstable.Iterator) int {
	end := 0
	for it.Next() {
		n := it.Node()
		end = int(n.Raw.Offset + n.Raw.Length)
	}
	return end
}

func lineEnd(data []byte, from int) int {
	if i := bytes.IndexByte(data[from:], '\n'); i >= 0 {
		return from + i + 1
	}
	return len(data)
}
