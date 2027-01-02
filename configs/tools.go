package configs

import (
	"regexp"
	"slices"
	"strings"
	"time"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

var toolName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func WebToolNames() []string { return []string{"web_search", "web_fetch"} }

type ToolArg struct {
	Text  string
	Input string
}

type ToolInput struct {
	Name        string
	Description string
}

type Tool struct {
	Name        string
	Description string
	Command     []ToolArg
	Inputs      []ToolInput
	Timeout     time.Duration
}

func (d *userDecoder) tools(doc map[string]any) error {
	tables, err := d.entries(doc, "tools")
	if err != nil {
		return err
	}
	for i, table := range tables {
		tool, err := d.tool(entryName("tools", i), table)
		if err != nil {
			return err
		}
		if j := slices.IndexFunc(d.user.Tools, func(t Tool) bool { return t.Name == tool.Name }); j >= 0 {
			return d.err("%s: name %q is already the name of %s", entryName("tools", i), tool.Name, entryName("tools", j))
		}
		d.user.Tools = append(d.user.Tools, tool)
	}
	return nil
}

func checkToolNames(path string, user User, own []string) error {
	for i, t := range user.Tools {
		if slices.Contains(own, t.Name) {
			return userError(path, "%s: name %q is one of Zest's own tools (%s); pick another name", entryName(toolsKey, i), t.Name, PlainList(own))
		}
	}
	return nil
}

func (d *userDecoder) tool(where string, table map[string]any) (Tool, error) {
	if err := d.entryKeys(where, table, "name", "description", "command", "inputs", timeoutField); err != nil {
		return Tool{}, err
	}
	name, err := d.requiredText(where, table, "name")
	if err != nil {
		return Tool{}, err
	}
	switch {
	case slices.Contains(WebToolNames(), name) && (d.user.Web == nil || *d.user.Web):
		return Tool{}, d.err("%s: name %q is the provider's web tool of that name, which the model gets while web.enabled is true; pick another name, or set web.enabled = false", where, name)
	case strings.HasPrefix(name, permission.ExtensionToolPrefix):
		return Tool{}, d.err("%s: name %q starts with %s, which Zest keeps for extension tools, named %s<extension>__<tool>; pick another name", where, name, permission.ExtensionToolPrefix, permission.ExtensionToolPrefix)
	case strings.Contains(name, "__"):
		return Tool{}, d.err("%s: name %q holds a double underscore (__), which Zest keeps for MCP tools, named <server>__<tool>", where, name)
	case !toolName.MatchString(name):
		return Tool{}, d.err("%s: name must be 1 to 64 lowercase letters, digits, underscores and hyphens, starting with a letter, got %q", where, name)
	}
	description, err := d.requiredText(where, table, "description")
	if err != nil {
		return Tool{}, err
	}
	if strings.TrimSpace(description) == "" {
		return Tool{}, d.err("%s: description must not be empty; it tells the model what the tool does", where)
	}
	inputs, err := d.inputs(where, table)
	if err != nil {
		return Tool{}, err
	}
	args, err := d.argv(where, table)
	if err != nil {
		return Tool{}, err
	}
	timeout, err := d.whole(table, timeoutField, 1, MaxTimeoutSeconds, "seconds")
	if err != nil {
		return Tool{}, prefixed(err, where+": ")
	}
	tool := Tool{Name: name, Description: description, Inputs: inputs, Timeout: time.Duration(timeout) * time.Second}
	used := map[string]bool{}
	for i, a := range args {
		ref := inputReference.FindStringSubmatch(a)
		inside := slices.IndexFunc(inputs, func(in ToolInput) bool { return strings.Contains(a, in.placeholder()) })
		switch {
		case ref != nil && i == 0:
			return Tool{}, d.err("%s: command argument 1 is the program, so it can't be the input %q", where, a)
		case ref != nil && !slices.ContainsFunc(inputs, func(in ToolInput) bool { return in.Name == ref[1] }):
			return Tool{}, d.err("%s: command argument %d is %q, but the input %q is not declared in inputs", where, i+1, a, ref[1])
		case ref != nil:
			used[ref[1]] = true
			tool.Command = append(tool.Command, ToolArg{Input: ref[1]})
		case inside >= 0:
			return Tool{}, d.err("%s: command argument %d, %q, uses the input %q inside a longer argument; an input must be a whole argument, %q", where, i+1, a, inputs[inside].Name, inputs[inside].placeholder())
		default:
			tool.Command = append(tool.Command, ToolArg{Text: a})
		}
	}
	for _, in := range inputs {
		if !used[in.Name] {
			return Tool{}, d.err("%s: inputs declares %q, but the command never uses it; use it as a whole argument, %q", where, in.Name, in.placeholder())
		}
	}
	return tool, nil
}

func (in ToolInput) placeholder() string {
	return "{" + in.Name + "}"
}

func (d *userDecoder) inputs(where string, table map[string]any) ([]ToolInput, error) {
	raw, ok := table["inputs"]
	if !ok {
		return nil, nil
	}
	t, ok := raw.(map[string]any)
	if !ok {
		return nil, d.err("%s: inputs must be a table of input names and their descriptions, such as { package = \"The Go package to test\" }", where)
	}
	var out []ToolInput
	for _, name := range sortedKeys(t) {
		if !inputName.MatchString(name) {
			return nil, d.err("%s: input name must be 1 to 64 lowercase letters, digits and underscores, starting with a letter, got %q", where, name)
		}
		desc, ok := t[name].(string)
		if !ok || strings.TrimSpace(desc) == "" {
			return nil, d.err("%s: input %q needs a description as a non-empty string, got %s", where, name, show(t[name]))
		}
		out = append(out, ToolInput{Name: name, Description: desc})
	}
	return out, nil
}
