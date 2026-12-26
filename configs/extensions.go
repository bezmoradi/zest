package configs

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	extensionsKey          = "extensions"
	bashTool               = "bash"
	sha256HexDigits        = 64
	MaxExtensionNameLength = 32
	KindOutputFilter       = "output_filter"
	KindCommandCheck       = "command_check"
	KindEditCheck          = "edit_check"
	KindTool               = "tool"
	extensionsHint         = "zest extension add, pin, on, off and remove change it"
)

type ExtensionUse struct {
	FilterTools []string
	CheckTools  []string
	Filter      bool
	Check       bool
	EditCheck   bool
	Tool        bool
}

func (u ExtensionUse) Kinds() []string {
	var kinds []string
	for _, k := range []struct {
		on   bool
		name string
	}{{u.Filter, KindOutputFilter}, {u.Check, KindCommandCheck}, {u.EditCheck, KindEditCheck}, {u.Tool, KindTool}} {
		if k.on {
			kinds = append(kinds, k.name)
		}
	}
	return kinds
}

type Extension struct {
	Name    string
	Module  string
	SHA256  string
	Grants  []permission.Door
	Enabled bool
	Use     ExtensionUse
}

func ValidExtensionName(name string) bool {
	if name == "" || len(name) > MaxExtensionNameLength || name[0] < 'a' || name[0] > 'z' {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

func (d *userDecoder) extensions(doc map[string]any) error {
	tables, err := d.entries(doc, extensionsKey)
	if err != nil {
		return err
	}
	for i, table := range tables {
		entry, err := d.extension(entryName(extensionsKey, i), table)
		if err != nil {
			return err
		}
		if j := slices.IndexFunc(d.user.Extensions, func(e Extension) bool { return e.Name == entry.Name }); j >= 0 {
			return d.err("%s: name %q is already the name of %s", entryName(extensionsKey, i), entry.Name, entryName(extensionsKey, j))
		}
		d.user.Extensions = append(d.user.Extensions, entry)
	}
	return nil
}

func (d *userDecoder) extension(where string, table map[string]any) (Extension, error) {
	if err := d.entryKeys(where, table, "name", "module", "sha256", "grants", "enabled", KindOutputFilter, KindCommandCheck, KindEditCheck, KindTool); err != nil {
		return Extension{}, err
	}
	entry := Extension{Enabled: true}
	var err error
	if entry.Name, err = d.requiredText(where, table, "name"); err != nil {
		return Extension{}, err
	}
	if !ValidExtensionName(entry.Name) {
		return Extension{}, d.err("%s: name %q must be 1 to %d lowercase letters, digits and hyphens, starting with a letter", where, entry.Name, MaxExtensionNameLength)
	}
	where = "extension " + entry.Name
	if entry.Module, err = d.requiredText(where, table, "module"); err != nil {
		return Extension{}, err
	}
	if !filepath.IsAbs(entry.Module) || filepath.Clean(entry.Module) != entry.Module {
		return Extension{}, d.err("%s: module must be an absolute path to the .wasm file, such as \"/home/me/src/tool/tool.wasm\", got %q", where, entry.Module)
	}
	if entry.SHA256, err = d.requiredText(where, table, "sha256"); err != nil {
		return Extension{}, err
	}
	if !sha256Hex(entry.SHA256) {
		return Extension{}, d.err("%s: sha256 must be %d lowercase hex digits; zest extension add writes it", where, sha256HexDigits)
	}
	if entry.Grants, err = d.grants(where, table); err != nil {
		return Extension{}, err
	}
	if raw, ok := table["enabled"]; ok {
		if entry.Enabled, ok = raw.(bool); !ok {
			return Extension{}, d.err("%s: enabled must be true or false, got %s", where, show(raw))
		}
	}
	if entry.Use, err = d.extensionUse(where, table); err != nil {
		return Extension{}, err
	}
	return entry, nil
}

func sha256Hex(s string) bool {
	if len(s) != sha256HexDigits {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func (d *userDecoder) grants(where string, table map[string]any) ([]permission.Door, error) {
	raw, ok := table["grants"]
	if !ok {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, d.err("%s: grants must be an array of door strings, such as [\"files.read:{project}\", \"exec\"]", where)
	}
	texts := make([]string, len(list))
	for i, item := range list {
		if texts[i], ok = item.(string); !ok {
			return nil, d.err("%s: grants item %d must be a door string, got %s", where, i+1, show(item))
		}
	}
	doors, err := permission.ParseDoors(texts)
	if err != nil {
		return nil, d.err("%s: grants: %v", where, err)
	}
	return doors, nil
}

func (d *userDecoder) extensionUse(where string, table map[string]any) (ExtensionUse, error) {
	var use ExtensionUse
	var err error
	if use.FilterTools, use.Filter, err = d.kindTools(where, table, KindOutputFilter); err != nil {
		return use, err
	}
	if use.CheckTools, use.Check, err = d.kindTools(where, table, KindCommandCheck); err != nil {
		return use, err
	}
	if err := use.CheckNames(d.user.Tools); err != nil {
		return use, d.err("%s: %v", where, err)
	}
	for _, kind := range []struct {
		name string
		on   *bool
	}{{KindEditCheck, &use.EditCheck}, {KindTool, &use.Tool}} {
		raw, ok := table[kind.name]
		if !ok {
			continue
		}
		if t, isTable := raw.(map[string]any); !isTable || len(t) != 0 {
			return use, d.err("%s: %s must be an empty table, %s = {}", where, kind.name, kind.name)
		}
		*kind.on = true
	}
	if len(use.Kinds()) == 0 {
		return use, d.err("%s: name at least one kind it is used for: output_filter = { tools = [...] }, command_check = { tools = [...] }, edit_check = {} or tool = {}", where)
	}
	return use, nil
}

func (u ExtensionUse) CheckNames(commandTools []Tool) error {
	for _, kind := range []struct {
		name  string
		tools []string
	}{{KindOutputFilter, u.FilterTools}, {KindCommandCheck, u.CheckTools}} {
		for i, name := range kind.tools {
			if slices.Contains(kind.tools[:i], name) {
				return fmt.Errorf("%s.tools names %s twice", kind.name, Quote(name))
			}
		}
	}
	for _, name := range u.CheckTools {
		if name != bashTool && !slices.ContainsFunc(commandTools, func(t Tool) bool { return t.Name == name }) {
			return fmt.Errorf("command_check tools names %q, which is neither bash nor a command tool of [[tools]]", name)
		}
	}
	return nil
}

func (d *userDecoder) kindTools(where string, table map[string]any, kind string) ([]string, bool, error) {
	raw, ok := table[kind]
	if !ok {
		return nil, false, nil
	}
	t, ok := raw.(map[string]any)
	if !ok {
		return nil, false, d.err("%s: %s must be a table, %s = { tools = [\"bash\"] }", where, kind, kind)
	}
	if k, unknown := unknownKey(t, "tools"); unknown {
		return nil, false, d.err("%s: unknown key %q in %s; %s", where, k, kind, meantKey(k, "it takes tools", "tools"))
	}
	list, ok := t["tools"].([]any)
	if !ok || len(list) == 0 {
		return nil, false, d.err("%s: %s.tools must be an array of 1 or more tool names, such as [\"bash\"]", where, kind)
	}
	tools := make([]string, 0, len(list))
	for i, item := range list {
		name, ok := item.(string)
		if !ok || name == "" || !PrintableASCII(name) {
			return nil, false, d.err("%s: %s.tools item %d must be a tool's exact name, such as \"bash\", got %s", where, kind, i+1, show(item))
		}
		tools = append(tools, name)
	}
	return tools, true, nil
}

func ExtensionBlock(e Extension) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[[%s]]\nname = %s\nmodule = %s\nsha256 = %s\n", extensionsKey, Quote(e.Name), Quote(e.Module), Quote(e.SHA256))
	grants := make([]string, len(e.Grants))
	for i, g := range e.Grants {
		grants[i] = Quote(g.String())
	}
	fmt.Fprintf(&b, "grants = [%s]\n", strings.Join(grants, ", "))
	if !e.Enabled {
		b.WriteString("enabled = false\n")
	}
	for _, kind := range []struct {
		on    bool
		name  string
		tools []string
	}{{e.Use.Filter, KindOutputFilter, e.Use.FilterTools}, {e.Use.Check, KindCommandCheck, e.Use.CheckTools}, {e.Use.EditCheck, KindEditCheck, nil}, {e.Use.Tool, KindTool, nil}} {
		if !kind.on {
			continue
		}
		if kind.tools == nil {
			fmt.Fprintf(&b, "%s = {}\n", kind.name)
			continue
		}
		quoted := make([]string, len(kind.tools))
		for i, t := range kind.tools {
			quoted[i] = Quote(t)
		}
		fmt.Fprintf(&b, "%s = { tools = [%s] }\n", kind.name, strings.Join(quoted, ", "))
	}
	return b.String()
}

type ModuleCopy func() (undo func() error, err error)

func runCopy(copyModule ModuleCopy, undo *func() error) error {
	if copyModule == nil {
		return nil
	}
	u, err := copyModule()
	*undo = u
	return err
}

func AddExtension(ctx context.Context, src Sources, e Extension, copyModule ModuleCopy) (string, error) {
	var undo func() error
	path, err := editList(ctx, src, extensionsKey, func(data []byte, old User, blank bool) ([]byte, error) {
		if slices.ContainsFunc(old.Extensions, func(o Extension) bool { return o.Name == e.Name }) {
			return nil, &ValueError{Problem: fmt.Sprintf("there is already an extension named %s; pick another --name, or remove it first", e.Name)}
		}
		if err := runCopy(copyModule, &undo); err != nil {
			return nil, err
		}
		return addEntry(data, blank, extensionsKey, ExtensionBlock(e))
	}, func(old, updated User) bool {
		return len(updated.Extensions) == len(old.Extensions)+1 && slices.EqualFunc(updated.Extensions[:len(old.Extensions)], old.Extensions, sameExtension) && sameExtension(updated.Extensions[len(old.Extensions)], e)
	})
	return path, undone(err, undo)
}

func undone(err error, undo func() error) error {
	if err != nil && undo != nil {
		return errors.Join(err, undo())
	}
	return err
}

func UpdateExtension(ctx context.Context, src Sources, e Extension, copyModule ModuleCopy) (string, error) {
	var undo func() error
	at := -1
	path, err := editList(ctx, src, extensionsKey, func(data []byte, old User, _ bool) ([]byte, error) {
		at = slices.IndexFunc(old.Extensions, func(o Extension) bool { return o.Name == e.Name })
		if at < 0 {
			return nil, &ValueError{Problem: fmt.Sprintf("there is no extension named %s; zest extension list shows them", e.Name)}
		}
		replaced, err := replaceExtension(data, at, old.Extensions[at], ExtensionBlock(e))
		if err != nil {
			return nil, err
		}
		if err := runCopy(copyModule, &undo); err != nil {
			return nil, err
		}
		return replaced, nil
	}, func(old, updated User) bool {
		want := slices.Clone(old.Extensions)
		want[at] = e
		return slices.EqualFunc(updated.Extensions, want, sameExtension)
	})
	return path, undone(err, undo)
}

func RemoveExtension(ctx context.Context, src Sources, name string) (string, error) {
	at := -1
	path, err := editList(ctx, src, extensionsKey, func(data []byte, old User, _ bool) ([]byte, error) {
		at = slices.IndexFunc(old.Extensions, func(o Extension) bool { return o.Name == name })
		if at < 0 {
			return nil, &ValueError{Problem: fmt.Sprintf("there is no extension named %s; zest extension list shows them", name)}
		}
		return removeEntry(data, extensionsKey, at, nil)
	}, func(old, updated User) bool {
		return slices.EqualFunc(updated.Extensions, slices.Delete(slices.Clone(old.Extensions), at, at+1), sameExtension)
	})
	return path, err
}

func replaceExtension(data []byte, index int, old Extension, block string) ([]byte, error) {
	n := -1
	blocks, err := tableBlocks(data, func(parts []string, array bool) bool {
		if array && slices.Equal(parts, []string{extensionsKey}) {
			n++
		}
		return n == index && len(parts) >= 1 && parts[0] == extensionsKey
	})
	if err != nil {
		return nil, err
	}
	if len(blocks) != 1 {
		return nil, &EditError{Problem: "extension " + old.Name + " isn't written as one [[extensions]] table"}
	}
	start, end := blocks[0][0], blocks[0][1]
	current := string(data[start:end])
	body := strings.TrimRight(current, "\n")
	if body+"\n" != ExtensionBlock(old) {
		return nil, &EditError{Problem: "extension " + old.Name + " isn't in the shape zest extension writes (a comment, another order or another spelling)"}
	}
	return slices.Concat(data[:start], []byte(strings.TrimSuffix(block, "\n")), data[start+len(body):]), nil
}

func sameExtension(a, b Extension) bool {
	return a.Name == b.Name && a.Module == b.Module && a.SHA256 == b.SHA256 && slices.Equal(a.Grants, b.Grants) && a.Enabled == b.Enabled &&
		slices.Equal(a.Use.FilterTools, b.Use.FilterTools) && slices.Equal(a.Use.CheckTools, b.Use.CheckTools) && a.Use.Filter == b.Use.Filter && a.Use.Check == b.Use.Check && a.Use.EditCheck == b.Use.EditCheck && a.Use.Tool == b.Use.Tool
}
