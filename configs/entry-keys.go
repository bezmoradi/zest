package configs

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

const (
	enabledField = "enabled"
	timeoutField = "timeout_seconds"
	arrayMark    = "[]"
)

type entryKey struct {
	list  string
	name  string
	field string
	kind  valueKind
	what  string
}

var entryFields = []entryKey{
	{list: mcpServersKey, field: enabledField, kind: kindBool, what: "MCP server"},
	{list: toolsKey, field: timeoutField, kind: kindWhole, what: "command tool"},
}

func mcpEnabledKey(server string) string {
	return mcpServersKey + "." + server + "." + enabledField
}

func ToolTimeoutKey(tool string) string {
	return toolsKey + "." + tool + "." + timeoutField
}

func entryOf(key string) (entryKey, bool) {
	for _, e := range entryFields {
		rest, inList := strings.CutPrefix(key, e.list+".")
		name, ofField := strings.CutSuffix(rest, "."+e.field)
		if inList && ofField && name != "" && !strings.Contains(name, ".") {
			e.name = name
			return e, true
		}
	}
	return entryKey{}, false
}

func (e entryKey) in(user User) bool {
	return slices.Contains(entryNames(e.list, user), e.name)
}

func (e entryKey) check(src Sources) error {
	paths, err := Locate(src)
	if err != nil {
		return err
	}
	user, err := LoadUser(paths.UserConfig())
	if err != nil {
		return err
	}
	if !e.in(user) {
		return keyErrorf("no %s named %s in %s; `zest config show` lists them", e.what, Quote(e.name), paths.UserConfig())
	}
	return nil
}

func TurnMCPServer(ctx context.Context, src Sources, name string, on bool) (Change, error) {
	key := mcpEnabledKey(name)
	if !ValidMCPServerName(name) {
		return Change{}, &KeyError{Problem: fmt.Sprintf("%s isn't an MCP server's name, which is 1 to %d letters, digits and -", Quote(name), MCPServerNameMaxBytes)}
	}
	now, err := GetValue(src, key)
	if err != nil {
		return Change{}, err
	}
	if now.Value == fmt.Sprint(on) {
		return chooseAgain(ctx, src, key, now.Value)
	}
	if on {
		return UnsetValue(ctx, src, key)
	}
	return SetValue(ctx, src, key, "false")
}

func chooseAgain(ctx context.Context, src Sources, key, literal string) (Change, error) {
	paths, err := Locate(src)
	if err != nil {
		return Change{}, err
	}
	path := paths.UserConfig()
	return Change{Path: path}, withUserFile(ctx, path, func(f userFile) error {
		return f.chosenAgain(src, paths, key, &literal)
	})
}

func editEntryValue(data []byte, parts []string, literal *string) ([]byte, error) {
	doc, err := decodeDoc("", data)
	if err != nil {
		return nil, err
	}
	list, ok := doc[toolsKey].([]any)
	if !ok {
		return nil, fmt.Errorf("%s holds no entries", toolsKey)
	}
	index := slices.IndexFunc(list, func(item any) bool { return entryNamed(item, parts[1]) })
	n := -1
	blocks, err := tableBlocks(data, func(header []string, array bool) bool {
		own := array && slices.Equal(header, []string{toolsKey})
		if own {
			n++
		}
		return own && n == index
	})
	if err != nil {
		return nil, err
	}
	if len(blocks) != 1 {
		return nil, &EditError{Problem: toolsKey + " isn't written as [[" + toolsKey + "]] tables"}
	}
	start, end := blocks[0][0], blocks[0][1]
	block, err := editValue(data[start:end], []string{toolsKey, arrayMark, parts[2]}, literal)
	if err != nil {
		return nil, err
	}
	return slices.Concat(data[:start], block, data[end:]), nil
}

func entryNamed(item any, name string) bool {
	table, ok := item.(map[string]any)
	return ok && table[nameField] == name
}
