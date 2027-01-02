package bash

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type CommandArg struct {
	Text  string
	Input string
}

type CommandInput struct {
	Name        string
	Description string
}

type CommandSpec struct {
	Name        string
	Description string
	Args        []CommandArg
	Inputs      []CommandInput
}

type Command struct {
	cfg    Config
	spec   CommandSpec
	schema []byte
}

var _ ports.Tool = (*Command)(nil)

type inputProperty struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

type inputSchemaDoc struct {
	Type                 string                   `json:"type"`
	Properties           map[string]inputProperty `json:"properties"`
	Required             []string                 `json:"required"`
	AdditionalProperties bool                     `json:"additionalProperties"`
}

func NewCommand(cfg Config, spec CommandSpec) (*Command, error) {
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.MaxOutputBytes <= 0 {
		cfg.MaxOutputBytes = defaultMaxOutputBytes
	}
	doc := inputSchemaDoc{Type: "object", Properties: map[string]inputProperty{}, Required: []string{}}
	for _, in := range spec.Inputs {
		doc.Properties[in.Name] = inputProperty{Type: "string", Description: in.Description}
		doc.Required = append(doc.Required, in.Name)
	}
	slices.Sort(doc.Required)
	schema, err := json.Marshal(doc, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("command tool %q: input schema: %w", spec.Name, err)
	}
	return &Command{cfg: cfg, spec: spec, schema: schema}, nil
}

func (c *Command) Name() string {
	return c.spec.Name
}

func (c *Command) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{
		Name:        c.spec.Name,
		Description: c.description(),
		InputSchema: c.schema,
		Opening:     c.opening(),
		Runs:        c.template(),
	}
}

func (c *Command) template() string {
	args := make([]string, len(c.spec.Args))
	for i, a := range c.spec.Args {
		args[i] = a.Text
		if a.Input != "" {
			args[i] = "{" + a.Input + "}"
		}
	}
	return execution.CommandLine(args)
}

const ownWordsStart = "\n\nIt asks for approval as a bash call does"

func (c *Command) opening() string {
	return strings.TrimSpace(c.spec.Description) + ownWordsStart
}

func (c *Command) description() string {
	return c.opening() + fmt.Sprintf(", and each call runs the command from the user's config without a shell, in the session root, so each input reaches it as one whole argument, exactly as given. "+
		"The result gives the exit code, stdout and stderr; a nonzero exit code is a normal result. "+
		"Each of stdout and stderr over %s keeps only its head and tail. "+
		"A command still running after %s is stopped.",
		byteSize(eachStream(c.cfg.MaxOutputBytes)), domain.FormatDuration(c.cfg.Timeout))
}

func (c *Command) unknownField(key string) error {
	if len(c.spec.Inputs) == 0 {
		return fmt.Errorf("unknown field %q; the tool takes no fields", key)
	}
	names := make([]string, 0, len(c.spec.Inputs))
	for _, in := range c.spec.Inputs {
		names = append(names, in.Name)
	}
	return fmt.Errorf("unknown field %q; the fields are %s", key, strings.Join(names, ", "))
}

func (c *Command) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	var values map[string]*string
	if err := toolinput.Decode(raw, maxInputBytes, &values); err != nil {
		return domain.PreparedCall{}, err
	}
	if values == nil {
		return domain.PreparedCall{}, errors.New("the input must be a JSON object")
	}
	for key := range values {
		if !slices.ContainsFunc(c.spec.Inputs, func(in CommandInput) bool { return in.Name == key }) {
			return domain.PreparedCall{}, c.unknownField(key)
		}
	}
	for _, in := range c.spec.Inputs {
		v := values[in.Name]
		if v == nil {
			return domain.PreparedCall{}, fmt.Errorf("%q is missing or null", in.Name)
		}
		if strings.ContainsRune(*v, 0) {
			return domain.PreparedCall{}, fmt.Errorf("%q contains a NUL character", in.Name)
		}
	}
	args, judged := make([]string, len(c.spec.Args)), make([]string, len(c.spec.Args))
	for i, a := range c.spec.Args {
		if a.Input == "" {
			args[i], judged[i] = a.Text, permission.JudgedAs(a.Text)
			continue
		}
		args[i] = *values[a.Input]
		judged[i] = args[i]
	}
	return domain.PreparedCall{
		CallID: callID,
		Tool:   c.spec.Name,
		Action: permission.Action{Kind: permission.ActionCommand, Tool: c.spec.Name, Command: execution.CommandLine(args), Judged: execution.CommandLine(judged)},
		Args:   args,
	}, nil
}

func (c *Command) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	what := "command tool " + c.spec.Name
	if call.Action.Kind != permission.ActionCommand || call.Action.Tool != c.spec.Name || len(call.Args) == 0 {
		return domain.Outcome{}, fmt.Errorf("%s: call %s is not one of its commands", what, call.CallID)
	}
	if execution.CommandLine(call.Args) != call.Action.Command {
		return domain.Outcome{}, errors.New(what + ": the arguments differ from the approved command")
	}
	return c.cfg.execute(ctx, what, execution.RunOptions{CallID: call.CallID, Args: call.Args}, call.HardenGit, hooks, "")
}
