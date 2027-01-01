package configs

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	toml "github.com/pelletier/go-toml/v2"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	UserFileName       = "config.toml"
	UserSchemaVersion  = 1
	maxUserFileBytes   = 1 << 20
	newUserFileMode    = 0o600
	maxCompactAtTokens = 100_000_000
	MaxOutputTokens    = 128_000
	MaxTurns           = 10_000
	MaxToolCalls       = 10_000
	MaxRunCostUSD      = 10_000
	MaxTimeoutSeconds  = 86_400
	MinOutputBytes     = 1024
	MaxOutputBytes     = 1 << 20
	MaxRetentionDays   = 100_000
	MinWatchSeconds    = 10
	MaxReadLines       = 8192
	MaxReadLineChars   = 65_536
	MaxPasteChipLines  = 1000
	MaxPasteChipChars  = 1_000_000
	MaxPromptHistory   = 100_000
	MaxResumedMessages = 1000
	MaxResumedLines    = 1000
	MaxMostUsed        = 10
	MinInstructions    = 1024
	MaxInstructions    = 256 * 1024
	maxExecutableBytes = 4096
	maxImageBytes      = 512
)

type User struct {
	Allow                []permission.Entry
	Deny                 []permission.Entry
	Ask                  []permission.Entry
	AutopilotAsks        *asks.Set
	CompactAtTokens      int
	Theme                string
	Notify               string
	Verbosity            string
	ContextUsage         string
	ModesPlace           string
	Suggestions          *bool
	HighlightCode        *bool
	PasteChipLines       int
	PasteChipChars       int
	PromptHistory        *int
	ResumedMessages      *int
	ResumedLines         *int
	MostUsed             *int
	Undo                 *bool
	InstructionsMaxBytes int
	CommandsKey          string
	Keys                 any
	ReadMaxLines         int
	ReadMaxLineChars     int
	WatchNotice          time.Duration
	WatchRepeat          time.Duration
	SettingsScope        string
	Found                bool
	Model                string
	ExploreModel         string
	BuilderModel         string
	MaxOutputTokens      int
	Provider             string
	Providers            map[string]map[string]any
	MaxTurns             int
	MaxToolCalls         int
	MaxRunCostMicroUSD   *int64
	Builder              *bool
	Autopilot            *bool
	ReadOnly             *bool
	Shell                string
	ShellRunner          string
	ShellTimeout         time.Duration
	MaxOutputBytes       int
	Compaction           string
	RetentionDays        int
	IsolateImage         string
	UpdatesCheck         *bool
	Web                  *bool
	Tools                []Tool
	Hooks                []Hook
	Items                []Item
	Extensions           []Extension
	MCPServers           []MCPServer
	AllowMCPTools        []permission.MCPAllowEntry
	AllowExtensionTools  []permission.ExtensionAllowEntry
	Telemetry            Telemetry

	named map[string]bool
}

func (u User) Names(key string) bool { return u.named[key] }

func namedKeys(prefix string, table map[string]any) map[string]bool {
	named := map[string]bool{}
	for name, value := range table {
		if inner, ok := value.(map[string]any); ok {
			maps.Copy(named, namedKeys(prefix+name+".", inner))
			continue
		}
		named[prefix+name] = true
	}
	return named
}

func (u User) Allowlist() permission.Allowlist {
	return permission.Allowlist{Entries: append([]permission.Entry(nil), u.Allow...)}
}

func (u User) Denylist() permission.Denylist {
	return permission.Denylist{Entries: append([]permission.Entry(nil), u.Deny...)}
}

func (u User) Asklist() permission.Asklist {
	return permission.Asklist{Entries: append([]permission.Entry(nil), u.Ask...)}
}

func (u User) AskKinds() asks.Set {
	if u.AutopilotAsks == nil {
		return asks.Defaults()
	}
	return slices.Clone(*u.AutopilotAsks)
}

func (p Paths) UserConfig() string {
	if p.File != "" {
		return p.File
	}
	return filepath.Join(p.Config, UserFileName)
}

type UserConfigError struct {
	Path    string
	Problem string
	key     string
	own     []string
}

func (e *UserConfigError) OwnWords() []string { return e.own }

func (e *UserConfigError) Error() string {
	return fmt.Sprintf("config %s: %s", e.Path, e.Problem)
}

type EnvironmentError struct {
	Problem string
}

func (e *EnvironmentError) Error() string {
	return e.Problem
}

func userError(path, format string, args ...any) error {
	problem := conversation.OwnErrorf(format, args...)
	return &UserConfigError{Path: path, Problem: problem.Error(), own: problem.OwnWords()}
}

func LoadUser(path string) (User, error) {
	return loadUserFile(path, false)
}

func loadUserFile(path string, required bool) (User, error) {
	data, err := readUserFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if broken := brokenLink(path); broken != nil {
			return User{}, userError(path, "%v", broken)
		}
		if required {
			return User{}, userError(path, "there is no such file (given with `--config`)")
		}
		return User{}, nil
	}
	if err != nil {
		return User{}, userError(path, "%v", err)
	}
	user, err := DecodeUser(path, data)
	if err != nil {
		return User{}, err
	}
	user.Found = true
	return user, nil
}

func brokenLink(path string) error {
	link := path
	info, err := os.Lstat(link)
	for errors.Is(err, fs.ErrNotExist) && link != filepath.Dir(link) {
		link = filepath.Dir(link)
		info, err = os.Lstat(link)
	}
	target := link
	for err == nil && info.Mode()&fs.ModeSymlink != 0 {
		var next string
		if next, err = os.Readlink(target); err != nil {
			break
		}
		if !filepath.IsAbs(next) {
			next = filepath.Dir(target) + string(filepath.Separator) + next
		}
		folder, name := filepath.Split(next)
		target = filepath.Clean(next)
		if folder, err = filepath.EvalSymlinks(folder); err != nil {
			break
		}
		target = filepath.Join(folder, name)
		info, err = os.Lstat(target)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	subject := "it"
	if link != path {
		subject = "its folder " + link
	}
	return fmt.Errorf("%s is a link to %s, which doesn't exist; bring that back, or delete the link to use the defaults", subject, target)
}

var errNotRegular = errors.New("not a regular file")

func readUserFile(path string) (_ []byte, err error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing %s: %w", path, cerr))
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotRegular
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

var byteOrderMark = []byte("\ufeff")

func decodeDoc(path string, data []byte) (map[string]any, error) {
	var doc map[string]any
	data = bytes.TrimPrefix(data, byteOrderMark)
	if err := toml.Unmarshal(data, &doc); err != nil {
		if de, ok := errors.AsType[*toml.DecodeError](err); ok {
			row, col := de.Position()
			if key := tooLargeKey(data, de); key != "" {
				return nil, userError(path, "line %d, column %d: %s holds a number too large for any setting", row, col, key)
			}
			return nil, userError(path, "line %d, column %d: %s", row, col, de.Error())
		}
		return nil, userError(path, "%v", err)
	}
	return doc, nil
}

type userDecoder struct {
	path string
	user User
}

func validateUser(path string, doc map[string]any) (User, error) {
	d := &userDecoder{path: path, user: User{named: namedKeys("", doc)}}
	if err := d.keys("", doc, "schema_version", "model", "explore", "builder", "provider", "agent", "shell", "context", "sessions", "isolate", "read", "instructions", "undo", "permissions", "updates", "web", "ui", "tools", "hooks", "mcp", "telemetry", "extensions"); err != nil {
		return User{}, err
	}
	version, ok := doc["schema_version"]
	if !ok {
		return User{}, userError(path, "schema_version is missing; set schema_version = %d", UserSchemaVersion)
	}
	if v, isInt := version.(int64); !isInt || v != UserSchemaVersion {
		return User{}, userError(path, "schema_version must be the whole number %d, got %s", UserSchemaVersion, show(version))
	}
	for _, step := range []func(map[string]any) error{d.model, d.explore, d.builder, d.provider, d.agent, d.shell, d.context, d.sessions, d.isolate, d.read, d.instructions, d.undo, d.permissions, d.updates, d.web, d.ui, d.tools, d.hooks, d.mcp, d.telemetry, d.extensions} {
		if err := step(doc); err != nil {
			return User{}, err
		}
	}
	return d.user, nil
}

func (d *userDecoder) err(format string, args ...any) error {
	return userError(d.path, format, args...)
}

func (d *userDecoder) keys(prefix string, table map[string]any, allowed ...string) error {
	for _, k := range sortedKeys(table) {
		if slices.Contains(allowed, k) {
			continue
		}
		where := ""
		if prefix != "" {
			where = " in [" + prefix + "]"
		}
		for _, a := range allowed {
			if strings.EqualFold(a, k) {
				return d.err("unknown key %q%s; keys are case-sensitive: did you mean %q?", k, where, a)
			}
		}
		return d.err("unknown key %q%s; %s", k, where, meantKey(k, "it takes "+PlainList(allowed), allowed...))
	}
	return nil
}

func (d *userDecoder) table(doc map[string]any, name string, allowed ...string) (map[string]any, error) {
	raw, ok := doc[name]
	if !ok {
		return nil, nil
	}
	table, ok := raw.(map[string]any)
	if !ok {
		return nil, d.err("%s must be a table, such as [%s]", name, name)
	}
	if err := d.keys(name, table, allowed...); err != nil {
		return nil, err
	}
	return table, nil
}

func (d *userDecoder) whole(table map[string]any, key string, min, max int64, unit string) (int, error) {
	raw, ok := table[key]
	if !ok {
		return 0, nil
	}
	n, isInt := raw.(int64)
	if !isInt || n < min || n > max {
		return 0, d.err("%s must be a whole number of %s from %d to %d, got %s", key, unit, min, max, show(raw))
	}
	return int(n), nil
}

func (d *userDecoder) limit(table map[string]any, key string, max int64, unit string) (int, error) {
	raw, ok := table[key]
	if !ok {
		return 0, nil
	}
	n, isInt := raw.(int64)
	if !isInt || n < 0 || n > max {
		return 0, d.err("%s must be a whole number of %s from 0 (no limit) to %d, got %s", key, unit, max, show(raw))
	}
	return int(n), nil
}

func (d *userDecoder) count(table map[string]any, key string, max int64, unit, zero string) (*int, error) {
	raw, ok := table[key]
	if !ok {
		return nil, nil
	}
	n, isInt := raw.(int64)
	if !isInt || n < 0 || n > max {
		return nil, d.err("%s must be a whole number of %s from 0 (%s) to %d, got %s", key, unit, zero, max, show(raw))
	}
	count := int(n)
	return &count, nil
}

func (d *userDecoder) flag(table map[string]any, key string) (*bool, error) {
	raw, ok := table[key]
	if !ok {
		return nil, nil
	}
	b, isBool := raw.(bool)
	if !isBool {
		return nil, d.err("%s must be true or false, got %s", key, show(raw))
	}
	return &b, nil
}

func (d *userDecoder) text(table map[string]any, key string) (string, bool, error) {
	raw, ok := table[key]
	if !ok {
		return "", false, nil
	}
	s, isString := raw.(string)
	if !isString {
		return "", false, d.err("%s must be a string, got %s", key, show(raw))
	}
	return s, true, nil
}

func notText(raw any, choices []string) string {
	return "must be a string, got " + show(raw) + ": write " + orList(choices)
}

func ValidShellName(exe string) bool {
	return exe != "" && len(exe) <= maxExecutableBytes && !strings.ContainsFunc(exe, unicode.IsControl)
}

func (d *userDecoder) choice(table map[string]any, key string, choices ...string) (string, error) {
	raw, ok := table[key]
	if !ok {
		return "", nil
	}
	s, isString := raw.(string)
	if !isString {
		return "", d.err("%s %s", key, notText(raw, choices))
	}
	if !slices.Contains(choices, s) {
		return "", d.err("%s must be %s, got %q", key, orList(choices), s)
	}
	return s, nil
}

func (d *userDecoder) model(doc map[string]any) error {
	t, err := d.table(doc, "model", "id", "max_output_tokens")
	if err != nil || t == nil {
		return err
	}
	id, ok, err := d.text(t, "id")
	if err != nil {
		return prefixed(err, "model.")
	}
	if ok {
		if problem := conversation.ModelProblem(id); problem != "" {
			return d.err("model.id %s, got %q", problem, id)
		}
		d.user.Model = id
	}
	n, err := d.whole(t, "max_output_tokens", 1, MaxOutputTokens, "tokens")
	if err != nil {
		return prefixed(err, "model.")
	}
	d.user.MaxOutputTokens = n
	return nil
}

func (d *userDecoder) explore(doc map[string]any) (err error) {
	d.user.ExploreModel, err = d.helperModel(doc, "explore")
	return err
}

func (d *userDecoder) builder(doc map[string]any) (err error) {
	d.user.BuilderModel, err = d.helperModel(doc, "builder")
	return err
}

func (d *userDecoder) helperModel(doc map[string]any, table string) (string, error) {
	t, err := d.table(doc, table, "model")
	if err != nil || t == nil {
		return "", err
	}
	id, ok, err := d.text(t, "model")
	if err != nil || !ok {
		return "", prefixed(err, table+".")
	}
	if problem := conversation.ModelProblem(id); problem != "" {
		return "", d.err("%s.model %s, got %q", table, problem, id)
	}
	return id, nil
}

func (d *userDecoder) instructions(doc map[string]any) error {
	t, err := d.table(doc, "instructions", "max_bytes")
	if err != nil || t == nil {
		return err
	}
	d.user.InstructionsMaxBytes, err = d.whole(t, "max_bytes", MinInstructions, MaxInstructions, "bytes")
	return prefixed(err, "instructions.")
}

func (d *userDecoder) undo(doc map[string]any) error {
	t, err := d.table(doc, "undo", "enabled")
	if err != nil || t == nil {
		return err
	}
	d.user.Undo, err = d.flag(t, "enabled")
	return prefixed(err, "undo.")
}

func (d *userDecoder) provider(doc map[string]any) error {
	raw, ok := doc["provider"]
	if !ok {
		return nil
	}
	table, ok := raw.(map[string]any)
	if !ok {
		return d.err("provider must be a table, such as [provider]")
	}
	for _, k := range sortedKeys(table) {
		if k == "name" {
			name, _, err := d.text(table, "name")
			if err != nil {
				return prefixed(err, "provider.")
			}
			if name == "" {
				return d.err("provider.name must not be empty")
			}
			d.user.Provider = name
			continue
		}
		sub, isTable := table[k].(map[string]any)
		if !isTable {
			if strings.EqualFold(k, "name") {
				return d.err("unknown key %q in [provider]; keys are case-sensitive: did you mean \"name\"?", k)
			}
			return d.err("unknown key %q in [provider]; %s", k, meantKey(k, "it takes name and a [provider.<name>] table per provider", "name"))
		}
		if d.user.Providers == nil {
			d.user.Providers = map[string]map[string]any{}
		}
		d.user.Providers[k] = sub
	}
	return nil
}

func (d *userDecoder) agent(doc map[string]any) error {
	t, err := d.table(doc, "agent", "max_turns", "max_tool_calls", "max_run_cost_usd", "builder", "autopilot", "read_only")
	if err != nil || t == nil {
		return err
	}
	if d.user.Builder, err = d.flag(t, "builder"); err != nil {
		return prefixed(err, "agent.")
	}
	if d.user.Autopilot, err = d.flag(t, "autopilot"); err != nil {
		return prefixed(err, "agent.")
	}
	if d.user.ReadOnly, err = d.flag(t, "read_only"); err != nil {
		return prefixed(err, "agent.")
	}
	if d.user.MaxTurns, err = d.limit(t, "max_turns", MaxTurns, "model replies"); err != nil {
		return prefixed(err, "agent.")
	}
	if d.user.MaxToolCalls, err = d.limit(t, "max_tool_calls", MaxToolCalls, "tool calls"); err != nil {
		return prefixed(err, "agent.")
	}
	raw, ok := t["max_run_cost_usd"]
	if !ok {
		return nil
	}
	micro, problem := runCostMicroUSD(dollarAmount(raw), show(raw))
	if problem != "" {
		return d.err("%s", problem)
	}
	d.user.MaxRunCostMicroUSD = &micro
	return nil
}

func dollarAmount(v any) float64 {
	switch v := v.(type) {
	case int64:
		return float64(v)
	case float64:
		return v
	}
	return math.NaN()
}

func runCostMicroUSD(usd float64, shown string) (int64, string) {
	if math.IsNaN(usd) || usd < 0 || usd > MaxRunCostUSD {
		return 0, fmt.Sprintf("%s must be a number of dollars from 0 (no limit) to %d, got %s", RunCostKey, MaxRunCostUSD, shown)
	}
	micro := int64(math.Round(usd * microUSDPerUSD))
	if usd > 0 && micro == 0 {
		return 0, fmt.Sprintf("%s must be 0 (no limit) or at least 0.000001, got %s", RunCostKey, shown)
	}
	return micro, ""
}

func (d *userDecoder) shell(doc map[string]any) error {
	t, err := d.table(doc, "shell", "executable", "runner", "timeout_seconds", "max_output_bytes", "watch_notice_seconds", "watch_repeat_seconds")
	if err != nil || t == nil {
		return err
	}
	exe, ok, err := d.text(t, "executable")
	if err != nil {
		return prefixed(err, "shell.")
	}
	if ok {
		if !ValidShellName(exe) {
			return d.err("shell.executable must be a program name or path of 1 to %d bytes with no control characters, got %q", maxExecutableBytes, exe)
		}
		d.user.Shell = exe
	}
	if d.user.ShellRunner, err = d.choice(t, "runner", keyChoices["shell.runner"]...); err != nil {
		return prefixed(err, "shell.")
	}
	seconds, err := d.whole(t, "timeout_seconds", 1, MaxTimeoutSeconds, "seconds")
	if err != nil {
		return prefixed(err, "shell.")
	}
	d.user.ShellTimeout = time.Duration(seconds) * time.Second
	if d.user.MaxOutputBytes, err = d.whole(t, "max_output_bytes", MinOutputBytes, MaxOutputBytes, "bytes"); err != nil {
		return prefixed(err, "shell.")
	}
	notice, err := d.whole(t, "watch_notice_seconds", MinWatchSeconds, MaxTimeoutSeconds, "seconds")
	if err != nil {
		return prefixed(err, "shell.")
	}
	d.user.WatchNotice = time.Duration(notice) * time.Second
	repeat, err := d.whole(t, "watch_repeat_seconds", MinWatchSeconds, MaxTimeoutSeconds, "seconds")
	if err != nil {
		return prefixed(err, "shell.")
	}
	d.user.WatchRepeat = time.Duration(repeat) * time.Second
	return nil
}

func (d *userDecoder) read(doc map[string]any) error {
	t, err := d.table(doc, "read", "max_lines", "max_line_chars")
	if err != nil || t == nil {
		return err
	}
	if d.user.ReadMaxLines, err = d.whole(t, "max_lines", 1, MaxReadLines, "lines"); err != nil {
		return prefixed(err, "read.")
	}
	if d.user.ReadMaxLineChars, err = d.whole(t, "max_line_chars", 1, MaxReadLineChars, "characters"); err != nil {
		return prefixed(err, "read.")
	}
	return nil
}

func (d *userDecoder) context(doc map[string]any) error {
	t, err := d.table(doc, "context", "compaction", "compact_at_tokens")
	if err != nil || t == nil {
		return err
	}
	if d.user.Compaction, err = d.choice(t, "compaction", keyChoices["context.compaction"]...); err != nil {
		return prefixed(err, "context.")
	}
	if d.user.CompactAtTokens, err = d.whole(t, "compact_at_tokens", MinCompactAtTokens, maxCompactAtTokens, "tokens"); err != nil {
		return prefixed(err, "context.")
	}
	return nil
}

func (d *userDecoder) sessions(doc map[string]any) error {
	t, err := d.table(doc, "sessions", "retention_days")
	if err != nil || t == nil {
		return err
	}
	if d.user.RetentionDays, err = d.whole(t, "retention_days", 1, MaxRetentionDays, "days"); err != nil {
		return prefixed(err, "sessions.")
	}
	return nil
}

var imageReference = regexp.MustCompile(`^(?:(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?)(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?)*(?::[0-9]+)?/)?[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*(?::[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})?(?:@[A-Za-z][A-Za-z0-9]*(?:[-_+.][A-Za-z][A-Za-z0-9]*)*:[0-9a-fA-F]{32,})?$`)

func ValidImage(ref string) bool {
	return len(ref) <= maxImageBytes && imageReference.MatchString(ref)
}

func (d *userDecoder) isolate(doc map[string]any) error {
	t, err := d.table(doc, "isolate", "image")
	if err != nil || t == nil {
		return err
	}
	image, ok, err := d.text(t, "image")
	if err != nil {
		return prefixed(err, "isolate.")
	}
	if !ok {
		return nil
	}
	if !ValidImage(image) {
		return d.err("isolate.image must be a container image reference such as debian:bookworm-slim or registry.example.com/team/dev@sha256:<digest>, got %q", image)
	}
	d.user.IsolateImage = image
	return nil
}

func (d *userDecoder) permissions(doc map[string]any) error {
	t, err := d.table(doc, "permissions", "autopilot_asks", "allow", "deny", "ask", "allow_mcp_tools", "allow_extension_tools")
	if err != nil || t == nil {
		return err
	}
	if raw, set := t["autopilot_asks"]; set {
		kinds, problem := decodeAskKinds(raw)
		if problem != "" {
			return d.err("%s", problem)
		}
		d.user.AutopilotAsks = &kinds
	}
	if d.user.AllowMCPTools, err = d.mcpTools(t); err != nil {
		return err
	}
	if d.user.AllowExtensionTools, err = d.extensionTools(t); err != nil {
		return err
	}
	if d.user.Allow, err = d.permissionEntries(t, "allow"); err != nil {
		return err
	}
	if d.user.Deny, err = d.permissionEntries(t, "deny"); err != nil {
		return err
	}
	d.user.Ask, err = d.permissionEntries(t, "ask")
	return err
}

func (d *userDecoder) permissionEntries(t map[string]any, key string) ([]permission.Entry, error) {
	raw, ok := t[key]
	if !ok {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, d.err("permissions.%s must be an array of entries", key)
	}
	entries := make([]permission.Entry, 0, len(list))
	for i, item := range list {
		entry, err := decodeEntry(item)
		if err != nil {
			return nil, d.err("permissions.%s entry %d: %v", key, i+1, err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (d *userDecoder) updates(doc map[string]any) error {
	t, err := d.table(doc, "updates", "check")
	if err != nil || t == nil {
		return err
	}
	raw, ok := t["check"]
	if !ok {
		return nil
	}
	check, isBool := raw.(bool)
	if !isBool {
		return d.err("updates.check must be true or false, got %s", show(raw))
	}
	d.user.UpdatesCheck = &check
	return nil
}

func (d *userDecoder) web(doc map[string]any) error {
	t, err := d.table(doc, "web", "enabled")
	if err != nil || t == nil {
		return err
	}
	raw, ok := t["enabled"]
	if !ok {
		return nil
	}
	enabled, isBool := raw.(bool)
	if !isBool {
		return d.err("web.enabled must be true or false, got %s", show(raw))
	}
	d.user.Web = &enabled
	return nil
}

func (d *userDecoder) ui(doc map[string]any) error {
	t, err := d.table(doc, "ui", "theme", "notify", "settings_scope", "verbosity", "context_usage", "modes_place", "suggestions", "highlight_code", "paste_chip_lines", "paste_chip_chars", "prompt_history", "resumed_messages", "resumed_lines", "most_used", "commands_key", "keys", "items")
	if err != nil || t == nil {
		return err
	}
	if err := d.uiDisplay(t); err != nil {
		return prefixed(err, "ui.")
	}
	if err := d.items(t); err != nil {
		return err
	}
	d.user.Keys = t["keys"]
	if d.user.Notify, err = d.choice(t, "notify", keyChoices["ui.notify"]...); err != nil {
		return prefixed(err, "ui.")
	}
	if d.user.SettingsScope, err = d.choice(t, "settings_scope", keyChoices["ui.settings_scope"]...); err != nil {
		return prefixed(err, "ui.")
	}
	if d.user.Verbosity, err = d.choice(t, "verbosity", keyChoices["ui.verbosity"]...); err != nil {
		return prefixed(err, "ui.")
	}
	value, ok := t["theme"]
	if !ok {
		return nil
	}
	name, isString := value.(string)
	if !isString || !ValidThemeName(name) {
		return d.err("ui.theme must be a theme name of %s, got %s", ThemeNameShape, show(value))
	}
	d.user.Theme = name
	return nil
}

func (d *userDecoder) uiDisplay(t map[string]any) error {
	var err error
	if d.user.ContextUsage, err = d.choice(t, "context_usage", keyChoices["ui.context_usage"]...); err != nil {
		return err
	}
	if d.user.ModesPlace, err = d.choice(t, "modes_place", keyChoices["ui.modes_place"]...); err != nil {
		return err
	}
	if d.user.Suggestions, err = d.flag(t, "suggestions"); err != nil {
		return err
	}
	if d.user.HighlightCode, err = d.flag(t, "highlight_code"); err != nil {
		return err
	}
	if d.user.PasteChipLines, err = d.whole(t, "paste_chip_lines", 1, MaxPasteChipLines, "lines"); err != nil {
		return err
	}
	if d.user.PasteChipChars, err = d.whole(t, "paste_chip_chars", 1, MaxPasteChipChars, "characters"); err != nil {
		return err
	}
	if d.user.PromptHistory, err = d.count(t, "prompt_history", MaxPromptHistory, "prompts", "no prompt history"); err != nil {
		return err
	}
	if d.user.ResumedMessages, err = d.count(t, "resumed_messages", MaxResumedMessages, "messages", "none shown"); err != nil {
		return err
	}
	if d.user.ResumedLines, err = d.count(t, "resumed_lines", MaxResumedLines, "lines", "every line"); err != nil {
		return err
	}
	if d.user.MostUsed, err = d.count(t, "most_used", MaxMostUsed, "commands", "none"); err != nil {
		return err
	}
	d.user.CommandsKey, _, err = d.text(t, "commands_key")
	return err
}

const ThemeNameShape = "1 to 64 lowercase letters, digits and hyphens, starting with a letter or digit"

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

func prefixed(err error, prefix string) error {
	if userErr, ok := errors.AsType[*UserConfigError](err); ok {
		return &UserConfigError{Path: userErr.Path, Problem: prefix + userErr.Problem, own: userErr.own}
	}
	return err
}

const largestPlainFloat = 1e21

func show(v any) string {
	switch x := v.(type) {
	case string:
		return fmt.Sprintf("%q", x)
	case float64:
		if math.IsNaN(x) {
			return "nan"
		}
		if math.IsInf(x, 0) {
			if x > 0 {
				return "inf"
			}
			return "-inf"
		}
		format := byte('f')
		if math.Abs(x) >= largestPlainFloat {
			format = 'g'
		}
		text := strconv.FormatFloat(x, format, -1, 64)
		if !strings.ContainsAny(text, ".e") {
			text += ".0"
		}
		return text
	case map[string]any:
		return "a table"
	case []any:
		return "an array"
	}
	return fmt.Sprintf("%v", v)
}

func PlainList(items []string) string {
	return cmp.Or(conversation.JoinAnd(items), "nothing")
}

func orList(items []string) string {
	return conversation.JoinOr(goQuoted(items))
}

func goQuoted(items []string) []string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = strconv.Quote(s)
	}
	return quoted
}

func sortedKeys[V any](table map[string]V) []string {
	keys := make([]string, 0, len(table))
	for k := range table {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func unknownKey(table map[string]any, allowed ...string) (string, bool) {
	for _, k := range sortedKeys(table) {
		if !slices.Contains(allowed, k) {
			return k, true
		}
	}
	return "", false
}

func meantKey(typed, otherwise string, allowed ...string) string {
	if near, ok := conversation.Closest(typed, allowed); ok {
		return fmt.Sprintf("did you mean %q?", near)
	}
	return otherwise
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
			return permission.Entry{}, fmt.Errorf("unknown key %q; %s", key, meantKey(key, "a table entry holds only prefix", "prefix"))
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
