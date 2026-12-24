package configs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	addCommand    = "add"
	removeCommand = "remove"
	inlineLead    = "v = "
	nameField     = "name"
	anyArguments  = "*"
)

var (
	patternKeys = []string{allowKey, denyKey, askKey}
	tableKeys   = []string{hooksKey, toolsKey, allowMCPKey, allowExtKey, mcpServersKey}
	bareKey     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

type ListChange struct {
	Path    string
	Entry   string
	Wrote   bool
	Warning string
}

func ListKeys() []string {
	return slices.Concat(patternKeys, tableKeys)
}

func ListEntries(src Sources, key string) ([]string, error) {
	if !slices.Contains(ListKeys(), key) {
		return nil, unknownKeyError(src, key, addCommand)
	}
	paths, err := Locate(src)
	if err != nil {
		return nil, err
	}
	user, err := LoadUser(paths.UserConfig())
	if err != nil {
		return nil, err
	}
	return listLabels(key, user), nil
}

func ParsePattern(text string) (permission.Entry, error) {
	words := strings.Fields(text)
	if len(words) == 0 {
		return permission.Entry{}, &ValueError{Problem: "a rule needs a command, such as npm test, or npm * for every npm command"}
	}
	entry := permission.ExactEntry(words...)
	if words[len(words)-1] == anyArguments {
		entry = permission.PrefixEntry(words[:len(words)-1]...)
	}
	if err := entry.Validate(); err != nil {
		return permission.Entry{}, &ValueError{Problem: fmt.Sprintf("%q isn't a rule Zest can write: %v", text, err)}
	}
	return entry, nil
}

func AddListEntry(ctx context.Context, src Sources, key, value string) (ListChange, error) {
	if err := checkListKey(src, key, addCommand); err != nil {
		return ListChange{}, err
	}
	block, label, name, err := newListEntry(key, value)
	if err != nil {
		return ListChange{}, err
	}
	change := ListChange{Entry: label}
	var asked []permission.Entry
	path, wrote, err := editList(ctx, src, key, func(data []byte, old User, blank bool) ([]byte, error) {
		if holdsEntry(key, old, block, label) || (name != "" && slices.Contains(entryNames(key, old), name)) {
			return nil, &ValueError{Problem: fmt.Sprintf("%s already holds %s; nothing was written", key, label)}
		}
		return addEntry(data, blank, key, block)
	}, func(old, updated User) bool {
		asked = updated.Ask
		before, after := renderList(key, old), renderList(key, updated)
		if key == mcpServersKey {
			return len(after) == len(before)+1 && slices.Contains(entryNames(key, updated), name) && containsAll(after, before)
		}
		return len(after) == len(before)+1 && slices.Equal(after[:len(before)], before)
	})
	change.Path, change.Wrote = path, wrote
	if err == nil && key == allowKey {
		entry, parseErr := ParsePattern(value)
		if parseErr != nil {
			return change, parseErr
		}
		change.Warning = permission.AllowEntryWarning(entry, permission.Asklist{Entries: asked})
	}
	return change, err
}

func RemoveListEntry(ctx context.Context, src Sources, key, which string) (ListChange, error) {
	if err := checkListKey(src, key, removeCommand); err != nil {
		return ListChange{}, err
	}
	var change ListChange
	at := -1
	path, wrote, err := editList(ctx, src, key, func(data []byte, old User, _ bool) ([]byte, error) {
		labels := listLabels(key, old)
		i, err := findEntry(key, which, old, labels)
		if err != nil {
			return nil, err
		}
		at, change.Entry = i, labels[i]
		return removeEntry(data, key, i, entryNames(key, old))
	}, func(old, updated User) bool {
		want := slices.Delete(renderList(key, old), at, at+1)
		return slices.Equal(renderList(key, updated), want)
	})
	change.Path, change.Wrote = path, wrote
	return change, err
}

func checkListKey(src Sources, key, command string) error {
	if key == telemetryHeadersKey {
		return &KeyError{Problem: key + " holds secret header values: edit the file by hand, so no value lands in your shell history"}
	}
	if key == extensionsKey {
		return &KeyError{Problem: key + " is a list of tables: " + extensionsHint}
	}
	if slices.Contains(ListKeys(), key) {
		return nil
	}
	if slices.Contains(SettableKeys(src), key) {
		return &KeyError{Problem: fmt.Sprintf("%s holds one value, not a list: zest config set changes it", key)}
	}
	return unknownKeyError(src, key, command)
}

func newListEntry(key, value string) (block, label, name string, err error) {
	if slices.Contains(patternKeys, key) {
		entry, err := ParsePattern(value)
		if err != nil {
			return "", "", "", err
		}
		return entry.String(), typedRule(entry), "", nil
	}
	order, fields, err := inlineTable(key, value)
	if err != nil {
		return "", "", "", err
	}
	switch key {
	case mcpServersKey:
		n, ok := fields[nameField].(string)
		if !ok || n == "" {
			return "", "", "", &ValueError{Problem: "an mcp.servers entry needs name = \"…\", the server's name, such as {name = \"github\", command = \"github-mcp\"}; nothing was written"}
		}
		order = slices.DeleteFunc(order, func(k string) bool { return k == nameField })
		body, err := tableBody(order, fields)
		if err != nil {
			return "", "", "", err
		}
		return "[mcp.servers." + tomlKey(n) + "]\n" + body, Quote(n), n, nil
	case allowMCPKey, allowExtKey:
		line, err := inlineValue(order, fields)
		if err != nil {
			return "", "", "", err
		}
		tool := textField(fields, "tool")
		return line, Quote(tool), tool, nil
	}
	body, err := tableBody(order, fields)
	if err != nil {
		return "", "", "", err
	}
	n := textField(fields, nameField)
	if key == toolsKey {
		return "[[" + key + "]]\n" + body, Quote(n), n, nil
	}
	block = "[[" + key + "]]\n" + body
	label, err = inlineValue(order, fields)
	if err != nil {
		return "", "", "", err
	}
	if u, err := DecodeUser(key, fmt.Appendf(nil, "schema_version = %d\n%s", UserSchemaVersion, block)); err == nil && len(u.Hooks) == 1 {
		label = hookText(u.Hooks[0], false)
	}
	return block, label, "", nil
}

func textField(fields map[string]any, key string) string {
	if s, ok := fields[key].(string); ok {
		return s
	}
	return ""
}

func inlineTable(key, value string) ([]string, map[string]any, error) {
	bad := func(problem string) error {
		return &ValueError{Problem: fmt.Sprintf("%s takes one TOML inline table, such as %s: %s; nothing was written", key, tableExample(key), problem)}
	}
	text := inlineLead + value
	var doc map[string]any
	if err := toml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, nil, bad("got " + strconv.Quote(value))
	}
	fields, ok := doc["v"].(map[string]any)
	if !ok || len(doc) != 1 {
		return nil, nil, bad("got " + strconv.Quote(value))
	}
	p := unstable.Parser{}
	p.Reset([]byte(text))
	if !p.NextExpression() || p.Expression().Value().Kind != unstable.InlineTable {
		return nil, nil, bad("got " + strconv.Quote(value))
	}
	var order []string
	members := p.Expression().Value().Children()
	for members.Next() {
		parts := keyParts(members.Node().Key())
		if len(parts) != 1 {
			return nil, nil, bad("write " + strings.Join(parts, ".") + " as a nested table, not a dotted key")
		}
		order = append(order, parts[0])
	}
	if len(order) == 0 {
		return nil, nil, bad("the table is empty")
	}
	return order, fields, nil
}

func tableExample(key string) string {
	switch key {
	case toolsKey:
		return `{name = "go_test", description = "Runs the Go tests.", command = ["go", "test", "./..."]}`
	case allowMCPKey:
		return `{tool = "github__get_issue", fingerprint = "…"}`
	case allowExtKey:
		return `{tool = "x_go-tools__issue", sha256 = "…"}`
	case mcpServersKey:
		return `{name = "github", command = "github-mcp"}`
	}
	return `{event = "turn_end", command = ["make", "check"]}`
}

func tableBody(order []string, fields map[string]any) (string, error) {
	var b strings.Builder
	for _, k := range order {
		v, err := tomlValue(fields[k])
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s = %s\n", tomlKey(k), v)
	}
	return b.String(), nil
}

func inlineValue(order []string, fields map[string]any) (string, error) {
	parts := make([]string, 0, len(order))
	for _, k := range order {
		v, err := tomlValue(fields[k])
		if err != nil {
			return "", err
		}
		parts = append(parts, tomlKey(k)+" = "+v)
	}
	return "{ " + strings.Join(parts, ", ") + " }", nil
}

func tomlKey(k string) string {
	if bareKey.MatchString(k) {
		return k
	}
	return Quote(k)
}

func tomlValue(v any) (string, error) {
	switch v := v.(type) {
	case string:
		return Quote(v), nil
	case bool:
		return strconv.FormatBool(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "", &ValueError{Problem: "a number in the entry isn't finite; nothing was written"}
		}
		literal := strconv.FormatFloat(v, 'f', -1, 64)
		if !strings.Contains(literal, ".") {
			literal += ".0"
		}
		return literal, nil
	case []any:
		items := make([]string, len(v))
		for i, item := range v {
			s, err := tomlValue(item)
			if err != nil {
				return "", err
			}
			items[i] = s
		}
		return "[" + strings.Join(items, ", ") + "]", nil
	case map[string]any:
		return inlineValue(sortedKeys(v), v)
	}
	return "", &ValueError{Problem: fmt.Sprintf("the entry holds a %T, which no config key takes; nothing was written", v)}
}

func addEntry(data []byte, blank bool, key, block string) ([]byte, error) {
	if short, ok := strings.CutPrefix(key, "permissions."); ok {
		lines := entryIndent + block + ",\n"
		if blank {
			return appendBlock(data, newUserFile(short, lines)), nil
		}
		return insertLines(data, short, lines)
	}
	if blank {
		return appendBlock(data, fmt.Appendf(nil, "schema_version = %d\n\n%s", UserSchemaVersion, block)), nil
	}
	return appendBlock(data, []byte("\n"+block)), nil
}

func findEntry(key, which string, old User, labels []string) (int, error) {
	if n, err := strconv.Atoi(which); err == nil {
		if n < 1 || n > len(labels) {
			return 0, &ValueError{Problem: fmt.Sprintf("%s has %s, so there is no entry %d; zest config show lists them", key, entryCount(len(labels)), n)}
		}
		return n - 1, nil
	}
	if slices.Contains(patternKeys, key) {
		entry, err := ParsePattern(which)
		if err != nil {
			return 0, err
		}
		if i := slices.IndexFunc(rules(key, old), entry.Equal); i >= 0 {
			return i, nil
		}
		return 0, &ValueError{Problem: fmt.Sprintf("%s holds no %s; zest config show lists its entries", key, typedRule(entry))}
	}
	if key == hooksKey {
		return 0, &ValueError{Problem: "a hook has no name: give its number as zest config show lists it, such as zest config remove hooks 1"}
	}
	if i := slices.Index(entryNames(key, old), which); i >= 0 {
		return i, nil
	}
	return 0, &ValueError{Problem: fmt.Sprintf("%s has no entry named %s; zest config show lists them", key, Quote(which))}
}

func holdsEntry(key string, u User, block, label string) bool {
	if slices.Contains(patternKeys, key) {
		return slices.Contains(renderList(key, u), block)
	}
	return slices.Contains(listLabels(key, u), label)
}

func rules(key string, u User) []permission.Entry {
	switch key {
	case allowKey:
		return u.Allow
	case denyKey:
		return u.Deny
	case askKey:
		return u.Ask
	}
	return nil
}

func entryCount(n int) string {
	if n == 1 {
		return "1 entry"
	}
	return strconv.Itoa(n) + " entries"
}

func listLabels(key string, u User) []string {
	switch key {
	case allowKey, denyKey, askKey:
		list := rules(key, u)
		out := make([]string, len(list))
		for i, e := range list {
			out[i] = typedRule(e)
		}
		return out
	case hooksKey:
		out := make([]string, len(u.Hooks))
		for i, h := range u.Hooks {
			out[i] = hookText(h, false)
		}
		return out
	}
	names := entryNames(key, u)
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = Quote(n)
	}
	return out
}

func entryNames(key string, u User) []string {
	var out []string
	switch key {
	case toolsKey:
		for _, t := range u.Tools {
			out = append(out, t.Name)
		}
	case allowMCPKey:
		out = permission.MCPToolNames(u.AllowMCPTools)
	case allowExtKey:
		out = permission.ExtensionToolNames(u.AllowExtensionTools)
	case mcpServersKey:
		for _, s := range u.MCPServers {
			out = append(out, s.Name)
		}
	}
	return out
}

func typedRule(e permission.Entry) string {
	rule := strings.Join(e.Words, " ")
	if e.Prefix {
		rule += " " + anyArguments
	}
	return rule
}

func renderList(key string, u User) []string {
	var out []string
	switch key {
	case toolsKey:
		for _, t := range u.Tools {
			out = append(out, fmt.Sprintf("%#v", t))
		}
	case hooksKey:
		for _, h := range u.Hooks {
			out = append(out, fmt.Sprintf("%#v", h))
		}
	case allowMCPKey:
		for _, e := range u.AllowMCPTools {
			out = append(out, mcpAllowLine(e))
		}
	case allowExtKey:
		for _, e := range u.AllowExtensionTools {
			out = append(out, extensionAllowLine(e))
		}
	case mcpServersKey:
		for _, s := range u.MCPServers {
			out = append(out, fmt.Sprintf("%#v", s))
		}
	default:
		for _, e := range rules(key, u) {
			out = append(out, e.String())
		}
	}
	return out
}

func containsAll(list, items []string) bool {
	for _, item := range items {
		if !slices.Contains(list, item) {
			return false
		}
	}
	return true
}

func editList(ctx context.Context, src Sources, key string, change func(data []byte, old User, blank bool) ([]byte, error), check func(old, updated User) bool) (_ string, _ bool, err error) {
	paths, err := Locate(src)
	if err != nil {
		return "", false, err
	}
	path := paths.UserConfig()
	target, err := resolveTarget(path)
	if err != nil {
		return path, false, err
	}
	unlock, err := lockFile(ctx, target)
	if err != nil {
		return path, false, err
	}
	defer func() {
		if uerr := unlock(); uerr != nil {
			err = errors.Join(err, uerr)
		}
	}()
	mode, data, err := currentFile(target)
	if err != nil {
		return path, false, err
	}
	old := User{}
	blank := data == nil
	if data != nil {
		doc, err := decodeDoc(path, data)
		if err != nil {
			return path, false, err
		}
		blank = len(doc) == 0
		if !blank {
			if old, err = validateUser(path, doc); err != nil {
				return path, false, err
			}
		}
	}
	updated, err := change(data, old, blank)
	if err != nil {
		if ee, ok := errors.AsType[*EditError](err); ok {
			ee.Path = path
		}
		return path, false, err
	}
	if err := listHolds(src, paths, path, updated, old, key, check); err != nil {
		return path, false, &ValueError{Problem: err.Error() + "; nothing was written"}
	}
	if err := writeAtomic(target, updated, mode); err != nil {
		return path, false, err
	}
	written, err := readUserFile(path)
	if err != nil {
		return path, true, fmt.Errorf("reading %s again: %w", path, err)
	}
	if err := listHolds(src, paths, path, written, old, key, check); err != nil {
		return path, true, fmt.Errorf("%s changed after it was written: %w", path, err)
	}
	return path, true, nil
}

func listHolds(src Sources, paths Paths, path string, data []byte, old User, key string, check func(old, updated User) bool) error {
	user, err := DecodeUser(path, data)
	if err != nil {
		return err
	}
	user.Found = true
	if _, err := settle(src, paths, user); err != nil {
		return err
	}
	if !check(old, user) {
		return fmt.Errorf("the file wouldn't hold exactly the changed %s", key)
	}
	return nil
}

func removeEntry(data []byte, key string, index int, names []string) ([]byte, error) {
	if short, ok := strings.CutPrefix(key, "permissions."); ok {
		return removeArrayItem(data, short, index)
	}
	var blocks [][2]int
	var err error
	if key == mcpServersKey {
		blocks, err = tableBlocks(data, func(parts []string, _ bool) bool {
			return len(parts) >= 3 && parts[0] == "mcp" && parts[1] == "servers" && parts[2] == names[index]
		})
	} else {
		n := -1
		blocks, err = tableBlocks(data, func(parts []string, array bool) bool {
			if array && slices.Equal(parts, []string{key}) {
				n++
			}
			return n == index && len(parts) >= 1 && parts[0] == key
		})
	}
	if err != nil {
		return nil, err
	}
	if len(blocks) == 0 {
		return nil, &EditError{Problem: key + " isn't written as [[" + key + "]] tables"}
	}
	var b bytes.Buffer
	last := 0
	for _, blk := range blocks {
		b.Write(data[last:blk[0]])
		last = blk[1]
	}
	b.Write(data[last:])
	if last == len(data) {
		return append(bytes.TrimRight(b.Bytes(), "\n"), '\n'), nil
	}
	return b.Bytes(), nil
}

func tableBlocks(data []byte, match func(parts []string, array bool) bool) ([][2]int, error) {
	type header struct {
		start   int
		matched bool
	}
	var headers []header
	p := unstable.Parser{}
	p.Reset(data)
	for p.NextExpression() {
		expr := p.Expression()
		if expr.Kind != unstable.Table && expr.Kind != unstable.ArrayTable {
			continue
		}
		start := bytes.LastIndexByte(data[:keyStart(expr.Key())], '\n') + 1
		headers = append(headers, header{start: start, matched: match(keyParts(expr.Key()), expr.Kind == unstable.ArrayTable)})
	}
	if err := p.Error(); err != nil {
		return nil, err
	}
	var blocks [][2]int
	for i, h := range headers {
		if !h.matched {
			continue
		}
		end := len(data)
		if i+1 < len(headers) {
			end = leadingComments(data, headers[i+1].start)
		}
		blocks = append(blocks, [2]int{h.start, end})
	}
	return blocks, nil
}

func keyStart(it unstable.Iterator) int {
	if it.Next() {
		return int(it.Node().Raw.Offset)
	}
	return 0
}

func leadingComments(data []byte, end int) int {
	for end > 0 {
		lineStart := bytes.LastIndexByte(data[:end-1], '\n') + 1
		line := bytes.TrimSpace(data[lineStart:end])
		if len(line) == 0 || line[0] != '#' {
			return end
		}
		end = lineStart
	}
	return end
}

func removeArrayItem(data []byte, key string, index int) ([]byte, error) {
	site, err := locateArray(data, key)
	if err != nil {
		return nil, fmt.Errorf("couldn't update the %s array: %w", key, err)
	}
	if !site.found {
		return nil, &EditError{Problem: "permissions." + key + " isn't written as an array"}
	}
	items, err := arrayItems(data, site.open, site.close)
	if err != nil {
		return nil, fmt.Errorf("couldn't update the %s array: %w", key, err)
	}
	if index >= len(items) {
		return nil, &EditError{Problem: "permissions." + key + " has fewer items than Zest read"}
	}
	start, end := items[index][0], items[index][1]
	after := skipBlanks(data, end, site.close)
	switch {
	case after < site.close && data[after] == ',':
		end = after + 1
	case index > 0:
		start = items[index-1][1]
	}
	lineStart := bytes.LastIndexByte(data[:start], '\n') + 1
	lineEnd := bytes.IndexByte(data[end:], '\n')
	if lineEnd >= 0 && len(bytes.TrimSpace(data[lineStart:start])) == 0 && len(bytes.TrimSpace(data[end:end+lineEnd])) == 0 && lineStart > site.open {
		start, end = lineStart, end+lineEnd+1
	}
	var b bytes.Buffer
	b.Write(data[:start])
	b.Write(data[end:])
	return b.Bytes(), nil
}

func skipBlanks(data []byte, i, end int) int {
	for i < end && (data[i] == ' ' || data[i] == '\t') {
		i++
	}
	return i
}

func arrayItems(data []byte, open, closeAt int) ([][2]int, error) {
	var items [][2]int
	depth, start := 0, -1
	i := open + 1
	for i < closeAt {
		c := data[i]
		switch {
		case c == '"' || c == '\'':
			if depth == 0 && start < 0 {
				start = i
			}
			j, err := skipString(data, i, closeAt)
			if err != nil {
				return nil, err
			}
			i = j
			if depth == 0 {
				items = append(items, [2]int{start, i})
				start = -1
			}
			continue
		case c == '#':
			for i < closeAt && data[i] != '\n' {
				i++
			}
			continue
		case c == '[' || c == '{':
			if depth == 0 {
				start = i
			}
			depth++
		case c == ']' || c == '}':
			depth--
			if depth < 0 {
				return nil, errors.New("unbalanced array")
			}
			if depth == 0 {
				items = append(items, [2]int{start, i + 1})
				start = -1
			}
		case depth == 0 && c != ',' && c != ' ' && c != '\t' && c != '\n' && c != '\r':
			return nil, errors.New("it holds a value that isn't a string, array or table")
		}
		i++
	}
	if depth != 0 {
		return nil, errors.New("unbalanced array")
	}
	return items, nil
}
