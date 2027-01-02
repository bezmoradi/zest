package configs

import (
	"bytes"
	"context"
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
)

var (
	patternKeys = []string{allowKey, denyKey, askKey}
	tableKeys   = []string{hooksKey, toolsKey, allowMCPKey, allowExtKey, mcpServersKey}
	bareKey     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

type ListChange struct {
	Path    string
	Entry   string
	Warning string
	Wrote   bool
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

func HookEntries(user User) []string {
	return listLabels(hooksKey, user)
}

func ParsePattern(text string) (permission.Entry, error) {
	words := strings.Fields(text)
	if len(words) == 0 {
		return permission.Entry{}, &ValueError{Problem: "a rule needs a command, such as npm test, or npm * for every npm command"}
	}
	entry := permission.ExactEntry(words...)
	if words[len(words)-1] == permission.AnyArguments {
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
	var asked permission.Asklist
	path, err := editList(ctx, src, key, func(data []byte, old User, blank bool) ([]byte, error) {
		if src.Writing != nil {
			held, err := heldAgain(src, key, block, old)
			if held || err != nil {
				return nil, err
			}
		}
		change.Wrote = true
		if holdsEntry(key, old, block, label) || (name != "" && slices.Contains(entryNames(key, old), name)) {
			return nil, &ValueError{Problem: fmt.Sprintf("%s already holds %s; nothing was written", key, label)}
		}
		data, started, err := withStartingRules(data, old, blank, key)
		if err != nil {
			return nil, err
		}
		return addEntry(data, blank && !started, key, block)
	}, func(old, updated User) bool {
		asked = updated.Asklist()
		before, after := renderList(key, old), renderList(key, updated)
		if key == mcpServersKey {
			return len(after) == len(before)+1 && slices.Contains(entryNames(key, updated), name) && containsAll(after, before)
		}
		return len(after) == len(before)+1 && slices.Equal(after[:len(before)], before)
	})
	change.Path = path
	if err == nil && key == allowKey {
		entry, parseErr := ParsePattern(value)
		if parseErr != nil {
			return change, parseErr
		}
		change.Warning = permission.AllowEntryWarning(entry, asked)
	}
	return change, err
}

func RemoveListEntry(ctx context.Context, src Sources, key, which string) (ListChange, error) {
	return removeFound(ctx, src, key, func(old User, labels []string) ([]int, error) {
		at, err := findEntry(key, which, old, labels)
		return []int{at}, err
	})
}

func RemoveListedEntry(ctx context.Context, src Sources, key, label string, nth int) (ListChange, error) {
	return removeFound(ctx, src, key, func(_ User, labels []string) ([]int, error) {
		at := placesOf(label, labels)
		if nth > len(at) {
			return nil, goneError(key, label)
		}
		return at[nth-1 : nth], nil
	})
}

func placesOf(label string, labels []string) []int {
	var at []int
	for i, l := range labels {
		if l == label {
			at = append(at, i)
		}
	}
	return at
}

func goneError(key, label string) error {
	return &ValueError{Problem: label + " is no longer in " + key + "; nothing was removed"}
}

func removeFound(ctx context.Context, src Sources, key string, find func(old User, labels []string) ([]int, error)) (ListChange, error) {
	if err := checkListKey(src, key, removeCommand); err != nil {
		return ListChange{}, err
	}
	var change ListChange
	var found []int
	path, err := editList(ctx, src, key, func(data []byte, old User, blank bool) (_ []byte, err error) {
		labels := listLabels(key, old)
		if found, err = find(old, labels); err != nil {
			if src.Writing == nil {
				return nil, err
			}
			user := src.InUse()
			used := listLabels(key, user)
			places, notUsed := find(user, used)
			if notUsed != nil {
				return nil, err
			}
			change.Entry = used[places[0]]
			src.Writing(user, withoutEntries(key, user, places))(true)
			return nil, nil
		}
		change.Wrote = true
		change.Entry = labels[found[0]]
		if slices.Contains(without(labels, found), change.Entry) {
			change.Warning = key + " held " + change.Entry + " more than once, so it still applies"
		}
		if data, _, err = withStartingRules(data, old, blank, key); err != nil {
			return nil, err
		}
		for _, i := range slices.Backward(found) {
			if data, err = removeEntry(data, key, i, entryNames(key, old)); err != nil {
				return nil, err
			}
		}
		return data, nil
	}, func(old, updated User) bool {
		return slices.Equal(renderList(key, updated), without(renderList(key, old), found))
	})
	change.Path = path
	return change, err
}

func heldAgain(src Sources, key, block string, old User) (bool, error) {
	alone, err := addEntry(nil, true, key, block)
	if err != nil {
		return false, err
	}
	entry, invalid := DecodeUser(key, alone)
	if invalid != nil {
		return false, nil
	}
	at := slices.Index(renderList(key, old), renderList(key, entry)[0])
	if at < 0 {
		return false, nil
	}
	src.Writing(withoutEntries(key, old, []int{at}), old)(true)
	return true, nil
}

func withoutEntries(key string, u User, places []int) User {
	switch key {
	case allowKey:
		u.Allow = without(u.Allow, places)
	case denyKey:
		u.Deny = without(u.Deny, places)
	case askKey:
		u.Ask = without(u.Ask, places)
	case hooksKey:
		u.Hooks = without(u.Hooks, places)
	case toolsKey:
		u.Tools = without(u.Tools, places)
	case allowMCPKey:
		u.AllowMCPTools = without(u.AllowMCPTools, places)
	case allowExtKey:
		u.AllowExtensionTools = without(u.AllowExtensionTools, places)
	case mcpServersKey:
		u.MCPServers = without(u.MCPServers, places)
	}
	return u
}

func without[E any](list []E, places []int) []E {
	list = slices.Clone(list)
	for _, i := range slices.Backward(places) {
		list = slices.Delete(list, i, i+1)
	}
	return list
}

func checkListKey(src Sources, key, command string) error {
	if key == TelemetryHeadersKey {
		return &KeyError{Problem: key + " holds secret header values: edit the file by hand, so no value lands in your shell history"}
	}
	if key == extensionsKey {
		return &KeyError{Problem: key + " is a list of tables: " + extensionsHint, own: []string{extensionsHint}}
	}
	if slices.Contains(ListKeys(), key) {
		return nil
	}
	if slices.Contains(SettableKeys(src), key) {
		return keyErrorf("%s holds one value, not a list: `zest config set` changes it", key)
	}
	return unknownKeyError(src, key, command)
}

func newListEntry(key, value string) (block, label, name string, err error) {
	if slices.Contains(patternKeys, key) {
		entry, err := ParsePattern(value)
		if err != nil {
			return "", "", "", err
		}
		return entry.String(), entry.Typed(), "", nil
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

func withStartingRules(data []byte, old User, blank bool, key string) (out []byte, started bool, err error) {
	if key != askKey || old.Names(askKey) {
		return data, false, nil
	}
	out, err = addEntry(data, blank, key, strings.Join(renderList(key, old), ",\n"+entryIndent))
	return out, true, err
}

func findEntry(key, which string, old User, labels []string) (int, error) {
	if n, err := strconv.Atoi(which); err == nil {
		if n < 1 || n > len(labels) {
			return 0, valueErrorf("%s has %s, so there is no entry %d; `zest config show` lists them", key, entryCount(len(labels)), n)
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
		return 0, valueErrorf("%s holds no %s; `zest config show` lists its entries", key, entry.Typed())
	}
	if key == hooksKey {
		return 0, valueErrorf("a hook has no name: give its number as `zest config show` lists it, such as `zest config remove hooks 1`")
	}
	if i := slices.Index(entryNames(key, old), which); i >= 0 {
		return i, nil
	}
	return 0, valueErrorf("%s has no entry named %s; `zest config show` lists them", key, Quote(which))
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
			out[i] = e.Typed()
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

func editList(ctx context.Context, src Sources, key string, change func(data []byte, old User, blank bool) ([]byte, error), check func(old, updated User) bool) (string, error) {
	paths, err := Locate(src)
	if err != nil {
		return "", err
	}
	path := paths.UserConfig()
	return path, changeUser(ctx, src, path, key, change, func(old User, data []byte) error {
		return listHolds(src, paths, path, data, old, key, check)
	})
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
		return notExactly(key)
	}
	return nil
}

func removeEntry(data []byte, key string, index int, names []string) ([]byte, error) {
	if short, ok := strings.CutPrefix(key, "permissions."); ok {
		return removeArrayItem(data, short, index)
	}
	form, match := "[["+key+"]]", nthOf(key, index)
	if key == mcpServersKey {
		form, match = "[mcp.servers.<name>]", func(parts []string, _ bool) bool {
			return len(parts) >= 3 && parts[0] == "mcp" && parts[1] == "servers" && parts[2] == names[index]
		}
	}
	return withoutTables(data, match, func() error {
		return &EditError{Problem: key + " isn't written as " + form + " tables"}
	})
}

func nthOf(key string, index int) func(parts []string, array bool) bool {
	n := -1
	return func(parts []string, array bool) bool {
		if array && slices.Equal(parts, []string{key}) {
			n++
		}
		return n == index && len(parts) >= 1 && parts[0] == key
	}
}

func tableBlocks(data []byte, match func(parts []string, array bool) bool) ([][2]int, error) {
	var blocks [][2]int
	inside := false
	p := unstable.Parser{}
	p.Reset(data)
	for p.NextExpression() {
		expr := p.Expression()
		switch expr.Kind {
		case unstable.Table, unstable.ArrayTable:
			inside = match(keyParts(expr.Key()), expr.Kind == unstable.ArrayTable)
			if inside {
				at := keyStart(expr.Key())
				blocks = append(blocks, [2]int{bytes.LastIndexByte(data[:at], '\n') + 1, lineEnd(data, at)})
			}
		case unstable.KeyValue:
			if inside {
				blocks[len(blocks)-1][1] = lineEnd(data, int(expr.Raw.Offset+expr.Raw.Length))
			}
		}
	}
	if err := p.Error(); err != nil {
		return nil, err
	}
	for i, block := range blocks {
		blocks[i][1] = skipEmptyLines(data, block[1])
	}
	return blocks, nil
}

func skipEmptyLines(data []byte, from int) int {
	for from < len(data) {
		next := lineEnd(data, from)
		if len(bytes.TrimSpace(data[from:next])) > 0 {
			break
		}
		from = next
	}
	return from
}

func keyStart(it unstable.Iterator) int {
	if it.Next() {
		return int(it.Node().Raw.Offset)
	}
	return 0
}

func removeArrayItem(data []byte, key string, index int) ([]byte, error) {
	site, err := foundArray(data, key)
	if err != nil {
		return nil, err
	}
	entries := arrayEntries(data, site)
	entry := entries[index]
	start, end := entry.start, entry.end
	line := bytes.LastIndexByte(data[:start], '\n') + 1
	commaBelow := noComma
	switch {
	case entry.comma != noComma && !bytes.Contains(data[end:entry.comma], []byte("\n")):
		end = skipBlanks(data, entry.comma+1)
	case index > 0 && entries[index-1].comma >= line:
		start = entries[index-1].comma
	default:
		commaBelow = entry.comma
	}
	rest := bytes.TrimSpace(data[end:lineEnd(data, end)])
	ownLine := index == 0 || entries[index-1].end <= line
	if ownLine && (len(rest) == 0 || rest[0] == '#') {
		if len(bytes.TrimSpace(data[line:start])) == 0 {
			start, end = line, lineEnd(data, end)
		} else {
			end += len(bytes.TrimRight(data[end:lineEnd(data, end)], "\r\n"))
		}
	}
	if commaBelow == noComma {
		return slices.Concat(data[:start], data[end:]), nil
	}
	return slices.Concat(data[:start], data[end:commaBelow], data[skipBlanks(data, commaBelow+1):]), nil
}

func skipBlanks(data []byte, i int) int {
	return i + len(data[i:]) - len(bytes.TrimLeft(data[i:], " \t"))
}
