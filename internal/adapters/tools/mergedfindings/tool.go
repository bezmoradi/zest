package mergedfindings

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const mergedFindingsSchema = `{"type":"object","additionalProperties":false,"required":["findings","risks"],"properties":{` +
	`"findings":{"type":"array","items":{"type":"object","additionalProperties":false,` +
	`"required":["title","severity","location","sources","evidence","fix","tested","group","claim"],"properties":{` +
	`"title":{"type":"string","description":"A one-line title."},` +
	`"severity":{"type":"string","enum":["Critical","High","Medium","Low"]},` +
	`"location":{"type":"string","description":"The main path:line."},` +
	`"sources":{"type":"array","items":{"type":"string"},"description":"The names of the reviewers that reported it."},` +
	`"evidence":{"type":"string"},` +
	`"fix":{"type":"string"},` +
	`"tested":{"type":"string","enum":["tested","untested"]},` +
	`"group":{"type":"string","enum":["fix now","your decision","won't fix"]},` +
	`"claim":{"type":"string"}}}},` +
	`"risks":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["title","check","sources"],"properties":{` +
	`"title":{"type":"string"},"check":{"type":"string"},"sources":{"type":"array","items":{"type":"string"}}}}}}}`

var (
	topKeys     = []string{"findings", "risks"}
	findingKeys = []string{"title", "severity", "location", "sources", "evidence", "fix", "tested", "group", "claim"}
	riskKeys    = []string{"title", "check", "sources"}
)

type Tool struct{}

var _ ports.MergeTool = Tool{}

func (Tool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{
		Name:        domain.MergedFindingsTool,
		Description: "Give Zest the merged list of findings and open risks. Call it once.",
		InputSchema: []byte(mergedFindingsSchema),
	}
}

func (Tool) Decode(input []byte) (domain.MergedFindings, error) {
	if err := strictJSON(input); err != nil {
		return domain.MergedFindings{}, err
	}
	top, err := object(input, topKeys)
	if err != nil {
		return domain.MergedFindings{}, err
	}
	var out domain.MergedFindings
	findings, err := list(top["findings"], "findings")
	if err != nil {
		return domain.MergedFindings{}, err
	}
	for i, raw := range findings {
		f, err := decodeFinding(raw)
		if err != nil {
			return domain.MergedFindings{}, fmt.Errorf("finding %d: %w", i+1, err)
		}
		out.Findings = append(out.Findings, f)
	}
	risks, err := list(top["risks"], "risks")
	if err != nil {
		return domain.MergedFindings{}, err
	}
	for i, raw := range risks {
		r, err := decodeRisk(raw)
		if err != nil {
			return domain.MergedFindings{}, fmt.Errorf("risk %d: %w", i+1, err)
		}
		out.Risks = append(out.Risks, r)
	}
	return out, nil
}

func decodeFinding(raw jsontext.Value) (domain.MergedFinding, error) {
	fields, err := object(raw, findingKeys)
	if err != nil {
		return domain.MergedFinding{}, err
	}
	var f domain.MergedFinding
	if err := stringFields(fields, stringField{"title", &f.Title}, stringField{"severity", &f.Severity},
		stringField{"location", &f.Location}, stringField{"evidence", &f.Evidence}, stringField{"fix", &f.Fix},
		stringField{"tested", &f.Tested}, stringField{"group", &f.Group}, stringField{"claim", &f.Claim}); err != nil {
		return domain.MergedFinding{}, err
	}
	if f.Sources, err = stringList(fields["sources"]); err != nil {
		return domain.MergedFinding{}, fmt.Errorf("sources: %w", err)
	}
	return f, nil
}

func decodeRisk(raw jsontext.Value) (domain.OpenRisk, error) {
	fields, err := object(raw, riskKeys)
	if err != nil {
		return domain.OpenRisk{}, err
	}
	var r domain.OpenRisk
	if err := stringFields(fields, stringField{"title", &r.Title}, stringField{"check", &r.Check}); err != nil {
		return domain.OpenRisk{}, err
	}
	if r.Sources, err = stringList(fields["sources"]); err != nil {
		return domain.OpenRisk{}, fmt.Errorf("sources: %w", err)
	}
	return r, nil
}

func strictJSON(input []byte) error {
	if !utf8.Valid(input) {
		return errors.New("it holds invalid UTF-8")
	}
	var v jsontext.Value
	err := json.Unmarshal(input, &v)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, jsontext.ErrDuplicateName):
		return errors.New("it repeats a field name")
	}
	return errors.New("it isn't valid JSON")
}

func object(raw []byte, keys []string) (map[string]jsontext.Value, error) {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errors.New("it isn't a JSON object")
	}
	for k := range fields {
		if !slices.Contains(keys, k) {
			return nil, fmt.Errorf("it has an unknown field %q", k)
		}
	}
	for _, k := range keys {
		if _, ok := fields[k]; !ok {
			return nil, fmt.Errorf("it lacks the field %q", k)
		}
	}
	return fields, nil
}

func list(raw jsontext.Value, name string) ([]jsontext.Value, error) {
	var out []jsontext.Value
	if err := json.Unmarshal(raw, &out); err != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("%s isn't a list", name)
	}
	return out, nil
}

func stringList(raw jsontext.Value) ([]string, error) {
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return nil, errors.New("it isn't a list of strings")
	}
	return out, nil
}

type stringField struct {
	name string
	dst  *string
}

func stringFields(fields map[string]jsontext.Value, want ...stringField) error {
	for _, f := range want {
		var v *string
		if err := json.Unmarshal(fields[f.name], &v); err != nil || v == nil {
			return fmt.Errorf("%s isn't a string", f.name)
		}
		*f.dst = *v
	}
	return nil
}
