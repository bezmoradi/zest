package wazero

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tetratelabs/wazero"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	describeMemoryBytes  = domain.MaxExtensionMemoryMiB << 20
	describeDeadline     = 10 * time.Second
	describeAnswerBytes  = 4 << 20
	maxErrorMessageBytes = 1000
)

type describeAnswer struct {
	ABI      *int          `json:"abi"`
	Describe *describeWire `json:"describe,omitzero"`
	Error    *errorWire    `json:"error,omitzero"`
}

type errorWire struct {
	Message *string `json:"message"`
}

type describeWire struct {
	BuiltRevision *int                      `json:"built_revision"`
	MinRevision   *int                      `json:"min_revision"`
	Resources     *resourcesWire            `json:"resources"`
	Kinds         map[string]jsontext.Value `json:"kinds"`
	Doors         *[]string                 `json:"doors"`
}

type resourcesWire struct {
	MemoryMiB      *int `json:"memory_mib"`
	TimeoutSeconds *int `json:"timeout_seconds"`
	MaxInputBytes  *int `json:"max_input_bytes"`
}

type filterWire struct {
	Sources *[]string `json:"sources"`
}

type emptyWire struct{}

type toolKindWire struct {
	Tools *[]toolWire `json:"tools"`
}

type toolWire struct {
	Name        *string        `json:"name"`
	Description *string        `json:"description"`
	InputSchema jsontext.Value `json:"input_schema"`
}

type minRevisionProbe struct {
	Describe struct {
		MinRevision *int `json:"min_revision"`
	} `json:"describe"`
}

func strict(data []byte, v any) error {
	return json.Unmarshal(data, v, json.RejectUnknownMembers(true))
}

func describeRequest() []byte {
	return fmt.Appendf(nil, `{"abi":%d,"revision":%d,"request":"describe","describe":{%s},%s}`+"\n", domain.ExtensionABI, domain.ExtensionRevision, noise(), noise())
}

func (l *Loader) describe(ctx context.Context, name string, compiled wazero.CompiledModule) (domain.ExtensionDescription, error) {
	runCtx, cancel := context.WithTimeout(ctx, describeDeadline)
	defer cancel()
	stdout := &capturedOutput{limit: describeAnswerBytes}
	if err := runInstance(runCtx, l.runtime, compiled, domain.ActiveExtension{}, nil, describeMemoryBytes, describeRequest(), stdout); err != nil {
		if ctx.Err() != nil {
			return domain.ExtensionDescription{}, ctx.Err()
		}
		if failure, ok := errors.AsType[*runFailure](err); ok {
			return domain.ExtensionDescription{}, domain.ExtensionDidNotStart(name, "didn't answer describe: %s", failure.detail)
		}
		return domain.ExtensionDescription{}, err
	}
	if stdout.overflow {
		return domain.ExtensionDescription{}, domain.RefuseExtension(name, "answered describe with more than 4 MiB")
	}
	description, err := decodeDescribe(stdout.data)
	if err != nil {
		return domain.ExtensionDescription{}, domain.RefuseExtension(name, "%v", err)
	}
	return description, nil
}

const shownAnswerChars = 20

func notJSON(answer []byte) error {
	if len(answer) == 0 {
		return errors.New("answered describe with nothing on standard output")
	}
	shown := []rune(strings.ToValidUTF8(string(answer[:min(len(answer), shownAnswerChars*utf8.UTFMax)]), "\uFFFD"))
	mark := ""
	if len(shown) > shownAnswerChars {
		shown, mark = shown[:shownAnswerChars], "…"
	}
	quoted := strings.TrimSuffix(strconv.Quote(string(shown)), `"`) + mark + `"`
	return fmt.Errorf("answered describe with %s, not with one JSON object alone: standard output is only for the answer, so print anything else to standard error", quoted)
}

func decodeDescribe(out []byte) (domain.ExtensionDescription, error) {
	data := bytes.Trim(out, " \t\r\n")
	if len(data) == 0 || data[0] != '{' {
		return domain.ExtensionDescription{}, notJSON(data)
	}
	var probe minRevisionProbe
	if err := json.Unmarshal(data, &probe); err == nil && probe.Describe.MinRevision != nil && *probe.Describe.MinRevision > domain.ExtensionRevision {
		return domain.ExtensionDescription{}, fmt.Errorf("needs revision %d; this Zest has revision %d: upgrade Zest", *probe.Describe.MinRevision, domain.ExtensionRevision)
	}
	var answer describeAnswer
	if err := strict(data, &answer); err != nil {
		return domain.ExtensionDescription{}, fmt.Errorf("answered describe with malformed JSON: %s", domain.ExtensionShown(err.Error()))
	}
	if answer.ABI == nil || *answer.ABI != domain.ExtensionABI {
		return domain.ExtensionDescription{}, fmt.Errorf("answered describe without \"abi\": %d", domain.ExtensionABI)
	}
	if answer.Error != nil {
		if answer.Describe != nil || answer.Error.Message == nil {
			return domain.ExtensionDescription{}, errors.New("answered describe with an error that isn't {\"message\": \"...\"} alone")
		}
		return domain.ExtensionDescription{}, fmt.Errorf("answered describe with an error: %s", domain.ExtensionShown(*answer.Error.Message))
	}
	if answer.Describe == nil {
		return domain.ExtensionDescription{}, errors.New("answered describe without \"describe\"")
	}
	return validateDescribe(answer.Describe)
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}

func validateDescribe(w *describeWire) (domain.ExtensionDescription, error) {
	var d domain.ExtensionDescription
	switch {
	case w.MinRevision == nil:
		return d, errors.New("describe has no min_revision")
	case *w.MinRevision < 0:
		return d, errors.New("describe's min_revision is below 0")
	case w.BuiltRevision == nil:
		return d, errors.New("describe has no built_revision")
	case *w.BuiltRevision < *w.MinRevision:
		return d, fmt.Errorf("describe's built_revision %d is below its min_revision %d", *w.BuiltRevision, *w.MinRevision)
	case w.Resources == nil:
		return d, errors.New("describe has no resources")
	case w.Kinds == nil:
		return d, errors.New("describe has no kinds")
	case w.Doors == nil:
		return d, errors.New("describe has no doors; write [] for none")
	}
	d.BuiltRevision, d.MinRevision = *w.BuiltRevision, *w.MinRevision
	resources, err := validateResources(w.Resources)
	if err != nil {
		return d, err
	}
	d.Resources = resources
	if err := validateKinds(&d, w.Kinds); err != nil {
		return d, err
	}
	for _, text := range *w.Doors {
		door, err := permission.ParseDoor(text)
		if errors.Is(err, permission.ErrUnknownDoor) {
			return d, fmt.Errorf("needs the door `%s`, which this Zest doesn't have: upgrade Zest", domain.ExtensionShown(text))
		}
		if err != nil {
			return d, fmt.Errorf("describe declares a door that doesn't parse: %s", domain.ExtensionShown(err.Error()))
		}
		if slices.Contains(d.Doors, door) {
			return d, fmt.Errorf("describe declares the door %s twice", door)
		}
		d.Doors = append(d.Doors, door)
	}
	return d, nil
}

func validateResources(r *resourcesWire) (domain.ExtensionResources, error) {
	for _, field := range []struct {
		name     string
		value    *int
		low, top int
	}{
		{"memory_mib", r.MemoryMiB, domain.MinExtensionMemoryMiB, domain.MaxExtensionMemoryMiB},
		{"timeout_seconds", r.TimeoutSeconds, domain.MinExtensionTimeout, domain.MaxExtensionTimeout},
		{"max_input_bytes", r.MaxInputBytes, domain.MinExtensionInputBytes, domain.MaxExtensionInputBytes},
	} {
		if field.value == nil {
			return domain.ExtensionResources{}, fmt.Errorf("describe's resources have no %s", field.name)
		}
		if *field.value < field.low || *field.value > field.top {
			return domain.ExtensionResources{}, fmt.Errorf("describe's resources.%s is %d; it must be %s to %s", field.name, *field.value, permission.GroupDigits(uint64(field.low)), permission.GroupDigits(uint64(field.top)))
		}
	}
	return domain.ExtensionResources{MemoryMiB: *r.MemoryMiB, TimeoutSeconds: *r.TimeoutSeconds, MaxInputBytes: *r.MaxInputBytes}, nil
}

func validateKinds(d *domain.ExtensionDescription, kinds map[string]jsontext.Value) error {
	for _, kind := range domain.ExtensionKindNames {
		raw, ok := kinds[kind]
		if !ok {
			continue
		}
		switch kind {
		case domain.KindOutputFilter:
			var f filterWire
			if err := strict(raw, &f); err != nil || f.Sources == nil {
				return fmt.Errorf("describe's kinds.output_filter must be {\"sources\": [...]}")
			}
			for _, source := range *f.Sources {
				if slices.Contains(domain.FilterSources, source) && !slices.Contains(d.Sources, source) {
					d.Sources = append(d.Sources, source)
				}
			}
			if len(d.Sources) == 0 {
				return fmt.Errorf("describe's kinds.output_filter names no source this Zest has (%s)", strings.Join(domain.FilterSources, ", "))
			}
		case domain.KindCommandCheck, domain.KindEditCheck:
			var e emptyWire
			if err := strict(raw, &e); err != nil {
				return fmt.Errorf("describe's kinds.%s must be {} in revision %d", kind, domain.ExtensionRevision)
			}
		case domain.KindTool:
			tools, err := validateTools(raw)
			if err != nil {
				return err
			}
			d.Tools = tools
		}
		d.Kinds = append(d.Kinds, kind)
	}
	if len(d.Kinds) == 0 {
		return fmt.Errorf("describe declares no kind this Zest knows (%s)", strings.Join(domain.ExtensionKindNames, ", "))
	}
	return nil
}

func validateTools(raw jsontext.Value) ([]domain.ExtensionTool, error) {
	var kind toolKindWire
	if err := strict(raw, &kind); err != nil || kind.Tools == nil {
		return nil, errors.New("describe's kinds.tool must be {\"tools\": [...]}")
	}
	list := *kind.Tools
	if len(list) == 0 || len(list) > domain.MaxExtensionTools {
		return nil, fmt.Errorf("describe declares %d tools; it may declare 1 to %d", len(list), domain.MaxExtensionTools)
	}
	tools := make([]domain.ExtensionTool, 0, len(list))
	for i, t := range list {
		if t.Name == nil || t.Description == nil || t.InputSchema == nil {
			return nil, fmt.Errorf("describe's tool %d needs name, description and input_schema", i+1)
		}
		if !domain.ValidExtensionToolName(*t.Name) {
			return nil, fmt.Errorf("describe's tool name %q must be 1 to %d lowercase letters, digits and _, starting with a letter, without __", domain.ExtensionShown(*t.Name), domain.MaxExtensionToolName)
		}
		if slices.ContainsFunc(tools, func(o domain.ExtensionTool) bool { return o.Name == *t.Name }) {
			return nil, fmt.Errorf("describe names the tool %s twice", *t.Name)
		}
		if len(*t.Description) == 0 || len(*t.Description) > domain.MaxExtensionToolText {
			return nil, fmt.Errorf("describe's tool %s has a description of %d bytes; it must be 1 to %s", *t.Name, len(*t.Description), permission.GroupDigits(domain.MaxExtensionToolText))
		}
		if err := validateSchema(*t.Name, t.InputSchema); err != nil {
			return nil, err
		}
		schema := t.InputSchema.Clone()
		if err := schema.Compact(jsontext.PreserveRawStrings(false)); err != nil {
			return nil, fmt.Errorf("describe's tool %s has an input_schema Zest can't read: %w", *t.Name, err)
		}
		tools = append(tools, domain.ExtensionTool{Name: *t.Name, Description: *t.Description, InputSchema: schema})
	}
	return tools, nil
}

func validateSchema(name string, schema jsontext.Value) error {
	if len(schema) > domain.MaxExtensionToolSchema {
		return fmt.Errorf("describe's tool %s has an input_schema of %s bytes; it may have at most %s", name, permission.GroupDigits(uint64(len(schema))), permission.GroupDigits(domain.MaxExtensionToolSchema))
	}
	var top struct {
		Type string `json:"type"`
	}
	if schema.Kind() != '{' || json.Unmarshal(schema, &top) != nil || top.Type != "object" {
		return fmt.Errorf("describe's tool %s needs an input_schema object whose type is \"object\"", name)
	}
	return nil
}
