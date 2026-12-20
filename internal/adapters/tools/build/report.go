package build

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	maxReportItems = 64
	reportSchema   = `{"type":"object","properties":{` +
		`"tasks":{"type":"array","description":"Every task ID of this build, each once.","items":{"type":"object","properties":{` +
		`"id":{"type":"string","description":"The task's ID as the build gave it."},` +
		`"status":{"type":"string","enum":["done","not_done","blocked"]},` +
		`"evidence":{"type":"string","description":"What shows the status: the check you ran and its result, or what is missing or blocks the task."}},` +
		`"required":["id","status","evidence"],"additionalProperties":false}},` +
		`"decisions":{"type":"array","items":{"type":"string"},"description":"Choices you made that the tasks didn't settle, each with its reason; empty when none."},` +
		`"found":{"type":"array","items":{"type":"string"},"description":"Problems you found and didn't fix; empty when none."},` +
		`"outside_changes":{"type":"array","items":{"type":"string"},"description":"Changes you made outside the tasks, each with its reason; empty when none."}},` +
		`"required":["tasks","decisions","found","outside_changes"],"additionalProperties":false}`
	reportAbout = "Hands your report on this build to Zest, which gives it to the main conversation. Call it once, when you are done: give every task ID of the build its status, done, not_done or blocked, with its evidence, and list your decisions, the problems you found and any changes outside the tasks. " +
		"Zest checks that every task ID is there once with evidence; it sends a report that misses one back once, naming what is missing, and takes the next as it is."
)

type ReportTool struct {
	sanitizer contracts.Sanitizer
}

var _ ports.Tool = (*ReportTool)(nil)

type reportInput struct {
	Tasks          *[]taskReportInput `json:"tasks"`
	Decisions      *[]string          `json:"decisions"`
	Found          *[]string          `json:"found"`
	OutsideChanges *[]string          `json:"outside_changes"`
}

type taskReportInput struct {
	ID       *string `json:"id"`
	Status   *string `json:"status"`
	Evidence *string `json:"evidence"`
}

func NewReport(sanitizer contracts.Sanitizer) (*ReportTool, error) {
	if sanitizer == nil {
		return nil, errors.New("build_report tool: no sanitizer")
	}
	return &ReportTool{sanitizer: sanitizer}, nil
}

func (t *ReportTool) Name() string {
	return domain.BuildReportTool
}

func (t *ReportTool) Spec() conversation.ToolSpec {
	return conversation.ToolSpec{Name: domain.BuildReportTool, Description: reportAbout, InputSchema: []byte(reportSchema), ReadOnly: true}
}

func (t *ReportTool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	if len(raw) > maxInputBytes {
		return domain.PreparedCall{}, fmt.Errorf("the input is %d bytes, over the %d-byte limit", len(raw), maxInputBytes)
	}
	var in reportInput
	if err := toolinput.Decode(raw, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	if in.Tasks == nil {
		return domain.PreparedCall{}, errors.New(`"tasks" is missing or null`)
	}
	if len(*in.Tasks) > maxReportItems {
		return domain.PreparedCall{}, fmt.Errorf(`"tasks" holds %d entries, over the limit of %d`, len(*in.Tasks), maxReportItems)
	}
	var r permission.BuildReport
	for i, task := range *in.Tasks {
		at := fmt.Sprintf("tasks[%d].", i)
		if err := text(at+"id", task.ID); err != nil {
			return domain.PreparedCall{}, err
		}
		if task.Status == nil {
			return domain.PreparedCall{}, fmt.Errorf("%q is missing or null", at+"status")
		}
		status := permission.TaskStatus(*task.Status)
		if status != permission.TaskDone && status != permission.TaskNotDone && status != permission.TaskBlocked {
			return domain.PreparedCall{}, fmt.Errorf("%q is %q; it must be done, not_done or blocked", at+"status", *task.Status)
		}
		if task.Evidence == nil {
			return domain.PreparedCall{}, fmt.Errorf("%q is missing or null", at+"evidence")
		}
		if strings.ContainsRune(*task.Evidence, 0) {
			return domain.PreparedCall{}, fmt.Errorf("%q contains a NUL character", at+"evidence")
		}
		r.Tasks = append(r.Tasks, permission.TaskReport{ID: *task.ID, Status: status, Evidence: *task.Evidence})
	}
	var err error
	if r.Decisions, err = items("decisions", in.Decisions); err != nil {
		return domain.PreparedCall{}, err
	}
	if r.Found, err = items("found", in.Found); err != nil {
		return domain.PreparedCall{}, err
	}
	if r.OutsideChanges, err = items("outside_changes", in.OutsideChanges); err != nil {
		return domain.PreparedCall{}, err
	}
	action := permission.Action{Kind: permission.ActionBuildReport, Tool: domain.BuildReportTool, Report: &r}
	return domain.PreparedCall{CallID: callID, Tool: domain.BuildReportTool, Action: action}, nil
}

func items(name string, in *[]string) ([]string, error) {
	if in == nil {
		return nil, fmt.Errorf("%q is missing or null; give an empty list when there is nothing", name)
	}
	if len(*in) > maxReportItems {
		return nil, fmt.Errorf("%q holds %d entries, over the limit of %d", name, len(*in), maxReportItems)
	}
	out := make([]string, 0, len(*in))
	for i, s := range *in {
		v := s
		if err := text(fmt.Sprintf("%s[%d]", name, i), &v); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (t *ReportTool) Execute(_ context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	if call.Action.Kind != permission.ActionBuildReport || call.Action.Report == nil {
		return domain.Outcome{}, fmt.Errorf("build_report tool: call %s is not a build_report call", call.CallID)
	}
	if hooks.Report == nil {
		text := "build_report failed: there is no build to report on"
		return domain.Outcome{Status: domain.StatusFailed, Content: text, IsError: true, Summary: text}, nil
	}
	text, sentBack := hooks.Report(*call.Action.Report)
	text = t.sanitizer.Sanitize(text)
	if sentBack {
		return domain.Outcome{Status: domain.StatusCompleted, Content: text, IsError: true, Summary: "sent back"}, nil
	}
	return domain.Outcome{Status: domain.StatusCompleted, Content: text, Summary: "recorded"}, nil
}
