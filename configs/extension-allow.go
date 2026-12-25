package configs

import (
	"fmt"
	"regexp"
	"strings"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	extensionAllowShape        = `{ tool = "x_<extension>__<tool>", sha256 = "<64 hex digits>" }`
	extensionToolSeparator     = "__"
	maxExtensionToolNameLength = 64
)

var extensionToolPart = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func ValidExtensionToolName(name string) bool {
	rest, ok := strings.CutPrefix(name, permission.ExtensionToolPrefix)
	if !ok || len(name) > maxExtensionToolNameLength {
		return false
	}
	extension, tool, ok := strings.Cut(rest, extensionToolSeparator)
	return ok && ValidExtensionName(extension) && extensionToolPart.MatchString(tool)
}

func (d *userDecoder) extensionTools(t map[string]any) ([]permission.ExtensionAllowEntry, error) {
	raw, ok := t["allow_extension_tools"]
	if !ok {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, d.err("permissions.allow_extension_tools must be an array of tables %s; an extension's sha256 is in its [[extensions]] entry", extensionAllowShape)
	}
	entries := make([]permission.ExtensionAllowEntry, 0, len(list))
	for i, item := range list {
		where := fmt.Sprintf("permissions.allow_extension_tools item %d", i+1)
		table, ok := item.(map[string]any)
		if !ok {
			return nil, d.err("%s must be a table %s, got %s", where, extensionAllowShape, show(item))
		}
		if err := d.entryKeys(where, table, "tool", "sha256"); err != nil {
			return nil, err
		}
		tool, err := d.requiredText(where, table, "tool")
		if err != nil {
			return nil, err
		}
		if !ValidExtensionToolName(tool) {
			return nil, d.err("%s: tool must be an extension tool name x_<extension>__<tool> of at most %d characters, got %s", where, maxExtensionToolNameLength, Quote(tool))
		}
		sum, err := d.requiredText(where, table, "sha256")
		if err != nil {
			return nil, err
		}
		if !lowerHex(sum, sha256HexDigits) {
			return nil, d.err("%s: sha256 must be the 64 lowercase hex digits of the extension's module, got %s", where, Quote(sum))
		}
		if _, twice := permission.FindExtensionAllow(entries, tool); twice {
			return nil, d.err("permissions.allow_extension_tools names %s twice", Quote(tool))
		}
		entries = append(entries, permission.ExtensionAllowEntry{Tool: tool, SHA256: sum})
	}
	return entries, nil
}
