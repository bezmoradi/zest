package reportfindings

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

const schema = `{"type":"object","additionalProperties":false,"required":["findings","risks"],"properties":{` +
	`"findings":{"type":"array","description":"Every finding of your report, most severe first; empty when there are none.","items":{"type":"object","additionalProperties":false,` +
	`"required":["title","severity","location","evidence","fix","tested","relation","group","claim"],"properties":{` +
	`"title":{"type":"string","description":"A one-line title."},` +
	`"severity":{"type":"string","enum":["Critical","High","Medium","Low"]},` +
	`"location":{"type":"string","description":"The main path:line, or a short description when there is none."},` +
	`"evidence":{"type":"string","description":"The decisive lines or reasoning, in at most three sentences."},` +
	`"fix":{"type":"string","description":"The correction you propose, or an empty string when you have none."},` +
	`"tested":{"type":"string","enum":["tested","untested"],"description":"tested only when you ran the fix and the failure went away."},` +
	`"relation":{"type":"string","enum":["introduced","made worse","there before"],"description":"introduced when the change brought the defect in; made worse when it was there and the change widens or exposes it; there before when the change leaves it as it was."},` +
	`"group":{"type":"string","enum":["fix now","your decision","won't fix"],"description":"fix now for a defect the change introduces that should be fixed before it merges, every Critical and High one included; your decision for a trade-off, a scope question or a fix whose cost the user should weigh; won't fix for a finding not worth fixing, one outside the change that it doesn't make worse, or one a recorded decision accepts."},` +
	`"claim":{"type":"string","description":"The finding as one testable claim, with its trigger, mechanism and consequence and the paths involved, but not your reasoning: an adjudicator who never saw your report checks it on its own."}}}},` +
	`"risks":{"type":"array","description":"The open risks and unproven concerns of your report, which are no findings; empty when there are none.","items":{"type":"object","additionalProperties":false,"required":["title","check"],"properties":{` +
	`"title":{"type":"string"},"check":{"type":"string","description":"The check that would settle it."}}}}}}`

const about = "Hands Zest the findings and open risks of your report and ends your review. Call it once, in the message that holds the report, after its text. Zest numbers the findings, shows them to the user and has each Critical or High one checked."

var (
	topKeys     = []string{"findings", "risks"}
	findingKeys = []string{"title", "severity", "location", "evidence", "fix", "tested", "relation", "group", "claim"}
	riskKeys    = []string{"title", "check"}
)

type Tool struct{}

var _ ports.FindingsTool = Tool{}

func (Tool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{
		Name:        domain.FindingsTool,
		Description: about,
		InputSchema: []byte(schema),
	}
}

func (Tool) Decode(input []byte) (domain.ReviewFindings, error) {
	if err := strictJSON(input); err != nil {
		return domain.ReviewFindings{}, err
	}
	top, err := object(input, topKeys)
	if err != nil {
		return domain.ReviewFindings{}, err
	}
	var out domain.ReviewFindings
	findings, err := list(top["findings"], "findings")
	if err != nil {
		return domain.ReviewFindings{}, err
	}
	for i, raw := range findings {
		f, err := decodeFinding(raw)
		if err != nil {
			return domain.ReviewFindings{}, fmt.Errorf("finding %d: %w", i+1, err)
		}
		out.Findings = append(out.Findings, f)
	}
	risks, err := list(top["risks"], "risks")
	if err != nil {
		return domain.ReviewFindings{}, err
	}
	for i, raw := range risks {
		r, err := decodeRisk(raw)
		if err != nil {
			return domain.ReviewFindings{}, fmt.Errorf("risk %d: %w", i+1, err)
		}
		out.Risks = append(out.Risks, r)
	}
	return out, nil
}

func decodeFinding(raw jsontext.Value) (domain.ReviewFinding, error) {
	fields, err := object(raw, findingKeys)
	if err != nil {
		return domain.ReviewFinding{}, err
	}
	var f domain.ReviewFinding
	if err := stringFields(fields, stringField{"title", &f.Title}, stringField{"severity", &f.Severity},
		stringField{"location", &f.Location}, stringField{"evidence", &f.Evidence}, stringField{"fix", &f.Fix},
		stringField{"tested", &f.Tested}, stringField{"relation", &f.Relation}, stringField{"group", &f.Group}, stringField{"claim", &f.Claim}); err != nil {
		return domain.ReviewFinding{}, err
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
