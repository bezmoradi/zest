package jsonl

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	"github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	typeHeader      = "header"
	dispositionKept = "kept"
	dispositionDrop = "discarded"
)

var stopKinds = map[conversation.StopKind]string{
	conversation.StopFinished:         "finished",
	conversation.StopToolUse:          "tool_use",
	conversation.StopOutputLimit:      "output_limit",
	conversation.StopContextLimit:     "context_limit",
	conversation.StopRefused:          "refused",
	conversation.StopUnexpected:       "unexpected",
	conversation.StopCompacted:        "compacted",
	conversation.StopCompactionFailed: "compaction_failed",
	conversation.StopPaused:           "paused",
}

var blockKinds = map[conversation.BlockKind]string{
	conversation.BlockText:       "text",
	conversation.BlockToolCall:   "tool_call",
	conversation.BlockToolResult: "tool_result",
	conversation.BlockOpaque:     "opaque",
}

var nativeHints = map[conversation.NativeHint]string{
	conversation.NativeShell:      "shell",
	conversation.NativeTextEditor: "text_editor",
}

var recordTypes = map[domain.RecordType]bool{
	domain.RecordUserMessage: true, domain.RecordAssistantMessage: true, domain.RecordToolRequested: true,
	domain.RecordToolRejected: true, domain.RecordApprovalResolved: true, domain.RecordToolStarted: true,
	domain.RecordToolLaunched: true, domain.RecordToolCompleted: true, domain.RecordNotRun: true,
	domain.RecordRunCompleted: true, domain.RecordRunFailed: true, domain.RecordRunCancelled: true,
	domain.RecordRecovery: true, domain.RecordConfigSnapshot: true, domain.RecordOutputLimitContinue: true,
	domain.RecordEditWriting: true, domain.RecordCompaction: true,
	domain.RecordPolicyChanged:   true,
	domain.RecordModelChanged:    true,
	domain.RecordHookRun:         true,
	domain.RecordLimitSummary:    true,
	domain.RecordUsage:           true,
	domain.RecordHookStarted:     true,
	domain.RecordReview:          true,
	domain.RecordAgent:           true,
	domain.RecordUserCommand:     true,
	domain.RecordReadOnlyChanged: true,
	domain.RecordBuilderChanged:  true,
	domain.RecordUndo:            true,
	domain.RecordBackgroundEnded: true,
	domain.RecordForked:          true,
	domain.RecordSnapshotBefore:  true,
	domain.RecordSnapshotAfter:   true,
	domain.RecordExtensionRun:    true,
	domain.RecordExtensionIO:     true,
	domain.RecordBuilderStarted:  true,
	domain.RecordThinkingDropped: true,
	domain.RecordEffort:          true,
	domain.RecordRequestFailed:   true,
	domain.RecordBuildEnded:      true,
}

var reviewOutcomes = map[string]bool{"finished": true, "stopped": true, "failed": true, "limit": true}

var discardReasons = map[domain.DiscardReason]bool{
	domain.DiscardOutputLimit: true, domain.DiscardRefused: true, domain.DiscardContextLimit: true,
	domain.DiscardUnexpectedStop: true, domain.DiscardRepeatedCallID: true, domain.DiscardCompaction: true,
}

var policyTriggers = map[string]bool{"resume": true, "reload": true, "always_allow": true, "stop_asking": true, "autopilot": true}

var callStates = map[domain.CallState]bool{
	domain.StateNone: true, domain.StateToolRequested: true, domain.StateApprovalResolved: true,
	domain.StateToolStarted: true, domain.StateToolLaunched: true, domain.StateEditWriting: true,
}

var resultStatuses = map[domain.ResultStatus]bool{
	domain.ResultCompleted: true, domain.ResultRejected: true, domain.ResultFailed: true, domain.ResultTimedOut: true,
	domain.ResultCancelled: true, domain.ResultNotRun: true, domain.ResultOutcomeUnknown: true,
}

func reverse[K comparable](m map[K]string) map[string]K {
	out := make(map[string]K, len(m))
	for k, v := range m {
		out[v] = k
	}
	return out
}

var (
	stopKindsByName  = reverse(stopKinds)
	blockKindsByName = reverse(blockKinds)
	nativeByName     = reverse(nativeHints)
)

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(field, s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s %q is not an RFC 3339 time", field, s)
	}
	return t, nil
}

func encodeLine(v any) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return append(escapeNonASCII(data), '\n'), nil
}

func escapeNonASCII(data []byte) []byte {
	var b strings.Builder
	b.Grow(len(data))
	const hex = "0123456789abcdef"
	unit := func(u rune) {
		b.WriteString(`\u`)
		b.WriteByte(hex[(u>>12)&0xf])
		b.WriteByte(hex[(u>>8)&0xf])
		b.WriteByte(hex[(u>>4)&0xf])
		b.WriteByte(hex[u&0xf])
	}
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		switch {
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0xffff):
			unit(r)
		case r > 0xffff:
			r -= 0x10000
			unit(0xd800 + (r>>10)&0x3ff)
			unit(0xdc00 + r&0x3ff)
		default:
			b.WriteByte(data[0])
		}
		data = data[size:]
	}
	return []byte(b.String())
}

func recordProblem(err error) error {
	if syntax, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
		if errors.Is(syntax.Err, jsontext.ErrDuplicateName) {
			return fmt.Errorf("the field %q appears twice", recordField(syntax.JSONPointer))
		}
		return fmt.Errorf("it isn't valid JSON at byte %d: %w", syntax.ByteOffset, syntax.Err)
	}
	semantic, ok := errors.AsType[*json.SemanticError](err)
	if !ok {
		return err
	}
	field := recordField(semantic.JSONPointer)
	switch {
	case errors.Is(semantic.Err, json.ErrUnknownName):
		return fmt.Errorf("unknown field %q", field)
	case field == "":
		return errors.New("it isn't a JSON object")
	}
	return fmt.Errorf("the field %q can't hold %s", field, kindName(semantic.JSONKind))
}

func kindName(k jsontext.Kind) string {
	switch k {
	case '"':
		return "a string"
	case '0':
		return "this number"
	case '{':
		return "an object"
	case '[':
		return "an array"
	case 't', 'f':
		return "true or false"
	case 'n':
		return "null"
	}
	return "this value"
}

func recordField(p jsontext.Pointer) string {
	var parts []string
	for token := range p.Tokens() {
		parts = append(parts, token)
	}
	return strings.Join(parts, ".")
}

func decodeStrict(line []byte, v any) error {
	return json.Unmarshal(line, v, json.RejectUnknownMembers(true))
}

func encodeHeader(h domain.Header) ([]byte, error) {
	runner := h.ShellRunner
	if runner == "" {
		runner = domain.RunnerLocal
	}
	if !domain.ValidRunner(runner) {
		return nil, fmt.Errorf("the header names an unknown shell runner %q", runner)
	}
	w := wireHeader{
		SchemaVersion: domain.SchemaVersion,
		Type:          typeHeader,
		SessionID:     h.SessionID,
		Created:       formatTime(h.Created),
		Root:          h.Root,
		Model:         h.Model,
		Provider:      h.Provider,
		ShellPath:     h.ShellPath,
		ShellVersion:  h.ShellVersion,
		ShellRunner:   runner,
		ZestVersion:   h.ZestVersion,
		System:        h.System,
		WebAccess:     encodeWebAccess(h.Web),
		Tools:         []wireTool{},
		ForkedFrom:    h.ForkedFrom,
		ForkedAtSeq:   h.ForkedAtSeq,
	}
	tools, err := encodeTools(h.Tools)
	if err != nil {
		return nil, err
	}
	w.Tools = append(w.Tools, tools...)
	return encodeLine(w)
}

func encodeWebAccess(s conversation.WebSwitch) *bool {
	if s == conversation.WebUnchanged {
		return nil
	}
	on := s == conversation.WebTurnedOn
	return &on
}

func decodeWebAccess(on *bool) conversation.WebSwitch {
	if on == nil {
		return conversation.WebUnchanged
	}
	return conversation.SwitchWeb(*on)
}

func encodeTools(specs []conversation.ToolSpec) ([]wireTool, error) {
	tools := make([]wireTool, 0, len(specs))
	for _, t := range specs {
		if !utf8.Valid(t.InputSchema) {
			return nil, fmt.Errorf("tool %q: the input schema is not valid UTF-8", t.Name)
		}
		tool := wireTool{Name: t.Name, Description: t.Description, InputSchema: string(t.InputSchema), Native: nativeHints[t.Native], Runs: t.Runs}
		for _, server := range t.Servers {
			tool.Servers = append(tool.Servers, wireToolServer(server))
		}
		tools = append(tools, tool)
	}
	return tools, nil
}

func decodeTools(wire []wireTool) ([]conversation.ToolSpec, error) {
	var specs []conversation.ToolSpec
	for _, t := range wire {
		native, ok := nativeByName[t.Native]
		if t.Native != "" && !ok {
			return nil, fmt.Errorf("tool %q has an unknown native hint %q", t.Name, t.Native)
		}
		if t.Name == "" || !jsontext.Value(t.InputSchema).IsValid() {
			return nil, fmt.Errorf("tool %q has no name or an input schema that isn't JSON", t.Name)
		}
		spec := conversation.ToolSpec{Name: t.Name, Description: t.Description, InputSchema: []byte(t.InputSchema), Native: native, Runs: t.Runs}
		for _, server := range t.Servers {
			spec.Servers = append(spec.Servers, conversation.ToolServer(server))
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func newerRoot(line []byte, err error) string {
	if !errors.Is(err, domain.ErrNewerSchema) {
		return ""
	}
	var h struct {
		Root string `json:"root"`
	}
	if json.Unmarshal(line, &h) != nil {
		return ""
	}
	return h.Root
}

func decodeHeader(line []byte) (domain.Header, error) {
	var env wireEnvelope
	if err := json.Unmarshal(line, &env); err != nil {
		return domain.Header{}, fmt.Errorf("the header is not valid: %w", recordProblem(err))
	}
	if env.Type != typeHeader {
		return domain.Header{}, fmt.Errorf("the first line is a %q record, not the header", env.Type)
	}
	if env.SchemaVersion > domain.SchemaVersion {
		return domain.Header{}, conversation.OwnErrorf("%w (journal schema version %d; this Zest reads version %d); run `zest update` to open it", domain.ErrNewerSchema, env.SchemaVersion, domain.SchemaVersion)
	}
	if env.SchemaVersion < 1 {
		return domain.Header{}, fmt.Errorf("the header has schema version %d", env.SchemaVersion)
	}
	var w wireHeader
	if err := json.Unmarshal(line, &w, json.RejectUnknownMembers(env.SchemaVersion == domain.SchemaVersion)); err != nil {
		return domain.Header{}, fmt.Errorf("the header is not valid: %w", recordProblem(err))
	}
	created, err := parseTime("created", w.Created)
	if err != nil {
		return domain.Header{}, err
	}
	if w.SessionID == "" || w.Root == "" || w.Model == "" || w.Provider == "" {
		return domain.Header{}, errors.New("the header lacks its session ID, root, model or provider")
	}
	if w.WebAccess == nil && w.SchemaVersion == domain.SchemaVersion {
		return domain.Header{}, errors.New("the header lacks web_access")
	}
	if problem := conversation.ModelProblem(w.Model); problem != "" {
		return domain.Header{}, fmt.Errorf("the header's model %s", problem)
	}
	runner := w.ShellRunner
	if runner == "" {
		runner = domain.RunnerLocal
	}
	if !domain.ValidRunner(runner) {
		return domain.Header{}, fmt.Errorf("the header names an unknown shell runner %q", w.ShellRunner)
	}
	h := domain.Header{
		SchemaVersion: w.SchemaVersion,
		SessionID:     w.SessionID,
		Created:       created,
		Root:          w.Root,
		Model:         w.Model,
		Provider:      w.Provider,
		ShellPath:     w.ShellPath,
		ShellVersion:  w.ShellVersion,
		ShellRunner:   runner,
		ZestVersion:   w.ZestVersion,
		System:        w.System,
		Web:           decodeWebAccess(w.WebAccess),
		ForkedFrom:    w.ForkedFrom,
		ForkedAtSeq:   w.ForkedAtSeq,
	}
	if (w.ForkedFrom == "") != (w.ForkedAtSeq == 0) || (w.ForkedFrom != "" && !domain.ValidSessionID(w.ForkedFrom)) || w.ForkedAtSeq < 0 {
		return domain.Header{}, errors.New("the header has forked_from without forked_at_seq, or the other way round")
	}
	if h.Tools, err = decodeTools(w.Tools); err != nil {
		return domain.Header{}, err
	}
	return h, nil
}

func encodeEntry(e domain.Entry) ([]byte, error) {
	w := wireEntry{Seq: e.Seq, ID: e.ID, ParentID: e.ParentID, Time: formatTime(e.Time), Type: string(e.Type), RunID: e.RunID}
	if e.Type.NestedCallRecord() || e.Agent != "" {
		w.ParentCall = e.ParentCallID
	}
	w.Agent = e.Agent
	switch e.Type {
	case domain.RecordUserMessage:
		text := e.Text
		w.Text, w.Typed, w.Note, w.Date, w.Mode = &text, e.Typed, e.Note, e.Date, string(e.Mode)
		w.AllByUser = slices.Equal(e.ByUser, []string{cmp.Or(e.Typed, e.Text)})
		if !w.AllByUser {
			w.ByUser = e.ByUser
		}
		w.Delivers = e.Delivers
		w.FromZest, w.WebAccess, w.ShellEnded = e.FromZest, encodeWebAccess(e.Web), e.ShellEnded
		tools, err := encodeTools(e.ToolChanges.Added)
		if err != nil {
			return nil, err
		}
		w.Tools, w.ToolsGone = tools, e.ToolChanges.Removed
		w.SkillsHash, w.FilesHash = e.Guide.Skills, e.Guide.Instructions
		images, err := encodeImages(e.Images, "the user message")
		if err != nil {
			return nil, err
		}
		w.Images = images
	case domain.RecordAssistantMessage, domain.RecordCompaction:
		if err := encodeAssistant(&w, e.Assistant); err != nil {
			return nil, err
		}
		w.LeftOut, w.StillSent = e.Assistant.LeftOut, e.Assistant.StillSent
	case domain.RecordToolRequested:
		w.CallID, w.Tool = e.CallID, e.Tool
		w.Action = encodeAction(e.Action)
	case domain.RecordApprovalResolved:
		allowed := e.Approval.Allowed
		w.CallID, w.Allowed, w.Source, w.Detail, w.Reason = e.CallID, &allowed, e.Approval.Source, e.Approval.Detail, e.Approval.Reason
	case domain.RecordToolStarted:
		w.CallID = e.CallID
	case domain.RecordBuildEnded:
		text := e.Text
		result, err := encodeResult(e.Result)
		if err != nil {
			return nil, err
		}
		w.CallID, w.Text, w.Result = e.CallID, &text, result
		for _, sent := range e.Corrections {
			w.Corrections = append(w.Corrections, wireCorrection(sent))
		}
	case domain.RecordBackgroundEnded:
		w.CallID, w.Snapshot = e.CallID, e.Snapshot
	case domain.RecordSnapshotBefore:
		text := e.Text
		w.Text, w.Snapshot, w.Repository, w.NothingRan = &text, e.Snapshot, e.Repository, e.NothingRan
		w.Continues = e.Continues
	case domain.RecordSnapshotAfter:
		w.Snapshot = e.Snapshot
		if e.Text != "" {
			text := e.Text
			w.Text = &text
		}
	case domain.RecordForked:
		if e.Text != "" {
			text := e.Text
			w.Text = &text
		}
	case domain.RecordUndo:
		text := e.Text
		w.Text, w.Began, w.Undone = &text, formatTime(e.Undo.Began), e.Undo.ID
		w.Restored, w.Removed, w.BroughtBack, w.Left, w.Failed, w.Unchecked, w.NotCovered = e.Undo.Restored, e.Undo.Removed, e.Undo.BroughtBack, e.Undo.Left, e.Undo.Failed, e.Undo.Unchecked, e.Undo.NotCovered
	case domain.RecordToolLaunched:
		w.CallID, w.PGID, w.StartTime = e.CallID, e.Launch.PGID, formatTime(e.Launch.StartTime)
	case domain.RecordEditWriting:
		before := e.Hashes.Before
		w.CallID, w.Before, w.After = e.CallID, &before, e.Hashes.After
	case domain.RecordModelChanged:
		w.Model = e.Model
	case domain.RecordReadOnlyChanged:
		on := e.ReadOnly
		w.ReadOnly = &on
	case domain.RecordBuilderChanged:
		on := e.Builder
		w.Builder = &on
	case domain.RecordBuilderStarted:
		tools, err := encodeTools(e.Tools)
		if err != nil {
			return nil, err
		}
		w.System, w.Tools = e.System, tools
	case domain.RecordEffort:
		w.Effort = e.Effort
	case domain.RecordThinkingDropped:
	case domain.RecordToolRejected, domain.RecordNotRun, domain.RecordToolCompleted:
		result, err := encodeResult(e.Result)
		if err != nil {
			return nil, err
		}
		w.CallID, w.Result = e.CallID, result
	case domain.RecordRunCompleted, domain.RecordRunFailed, domain.RecordRunCancelled:
		code := e.End.ExitCode
		w.Reason, w.Limit, w.ExitCode, w.Message = e.End.Reason, e.End.Limit, &code, e.End.Message
	case domain.RecordRecovery:
		if err := encodeRecovery(&w, e); err != nil {
			return nil, err
		}
	case domain.RecordConfigSnapshot:
		for _, s := range e.Config {
			w.Config = append(w.Config, wireSetting{Name: s.Name, Value: s.Value})
		}
	case domain.RecordPolicyChanged:
		encodePolicy(&w, e.Policy)
	case domain.RecordHookRun:
		encodeHook(&w, e)
	case domain.RecordExtensionRun:
		encodeExtension(&w, e)
	case domain.RecordExtensionIO:
		encodeDoor(&w, e)
	case domain.RecordHookStarted:
		encodeHookStart(&w, e)
	case domain.RecordOutputLimitContinue, domain.RecordLimitSummary:
		text := e.Text
		w.Text = &text
	case domain.RecordUsage:
		w.Usage = encodeUsage(e.Usage)
	case domain.RecordRequestFailed:
		w.RequestID, w.ErrorKind, w.Status, w.Message = e.Failed.RequestID, e.Failed.Kind, e.Failed.Status, e.Failed.Message
	case domain.RecordReview:
		if !reviewOutcomes[e.Review.Outcome] {
			return nil, fmt.Errorf("a review record with an unknown outcome %q", e.Review.Outcome)
		}
		text := e.Text
		w.Text, w.Outcome, w.Path, w.Focus = &text, e.Review.Outcome, e.Review.Path, e.Review.Focus
	case domain.RecordAgent:
		if !reviewOutcomes[e.AgentRun.Outcome] || e.AgentRun.Name == "" || e.AgentRun.Task == "" {
			return nil, fmt.Errorf("an agent record without a name, a task or a known outcome (%q)", e.AgentRun.Outcome)
		}
		text := e.Text
		w.Text, w.Outcome, w.Name, w.Task = &text, e.AgentRun.Outcome, e.AgentRun.Name, e.AgentRun.Task
	case domain.RecordUserCommand:
		if e.OwnCommand.Command == "" {
			return nil, errors.New("a user_command record without its command")
		}
		result, err := encodeResult(e.OwnCommand.Result)
		if err != nil {
			return nil, err
		}
		w.Command, w.Result = e.OwnCommand.Command, result
	default:
		return nil, fmt.Errorf("unknown record type %q", e.Type)
	}
	return encodeLine(w)
}

func encodeImages(images []conversation.Image, owner string) ([]wireImage, error) {
	var out []wireImage
	for i, img := range images {
		if !conversation.KnownMediaType(img.MediaType) || len(img.Data) == 0 || !utf8.ValidString(img.Name) || !utf8.ValidString(img.Path) {
			return nil, fmt.Errorf("image %d of %s has no data, an unknown media type %q or a name or path that isn't UTF-8", i+1, owner, img.MediaType)
		}
		out = append(out, wireImage{Name: img.Name, MediaType: img.MediaType, Number: img.Number, Path: img.Path, SourceSum: img.SourceSum, Data: img.Data})
	}
	return out, nil
}

func decodeImages(images []wireImage, owner string) ([]conversation.Image, error) {
	var out []conversation.Image
	for i, w := range images {
		if !conversation.KnownMediaType(w.MediaType) || len(w.Data) == 0 || w.Number < 0 {
			return nil, fmt.Errorf("image %d of %s has no data, a negative number or an unknown media_type %q", i+1, owner, w.MediaType)
		}
		out = append(out, conversation.Image{Name: w.Name, MediaType: w.MediaType, Data: w.Data, Number: w.Number, Path: w.Path, SourceSum: w.SourceSum})
	}
	return out, nil
}

func encodeAction(a domain.Action) *wireAction {
	w := &wireAction{Kind: a.Kind, Command: a.Command, Background: a.Background}
	if a.Kind == domain.ActionShell {
		w.Operation, w.ShellID, w.WaitSeconds = a.Operation, a.ShellID, a.WaitSeconds
	}
	if a.Kind == domain.ActionSkill {
		w.Skill, w.File = a.Skill, a.File
	}
	if a.Kind == domain.ActionMCP || a.Kind == domain.ActionExtension {
		w.Server, w.Name, w.Args = a.Server, a.Name, a.Args
	}
	if a.Kind == domain.ActionRead {
		w.Path, w.Location, w.Offset, w.Limit = a.Path, a.Location, a.Offset, a.Limit
	}
	if a.Kind == domain.ActionSearch {
		w.Path, w.Location, w.Pattern, w.Name = a.Path, a.Location, a.Pattern, a.Name
	}
	if a.Kind == domain.ActionExplore {
		w.Question, w.Helper, w.Operation = a.Question, a.Helper, a.Operation
	}
	if a.Kind == domain.ActionBuild {
		tasks := make([]wireTask, 0, len(a.Tasks))
		for _, t := range a.Tasks {
			tasks = append(tasks, wireTask{ID: t.ID, Task: t.Task, DoneWhen: t.DoneWhen})
		}
		w.Question, w.Tasks, w.Fresh = a.Question, &tasks, a.Fresh
	}
	if a.Kind == domain.ActionQuestion {
		choices := make([]wireChoice, 0, len(a.Choices))
		for _, c := range a.Choices {
			choices = append(choices, wireChoice{Text: c.Text, Detail: c.Detail})
		}
		w.Question, w.Choices = a.Question, &choices
	}
	if a.Kind == domain.ActionBuildDiff {
		w.Path = a.Path
	}
	if a.Kind == domain.ActionBuildMessage {
		w.Question = a.Question
	}
	if a.Kind == domain.ActionToolbox {
		w.Operation, w.Pattern, w.Server, w.Name, w.Offset = a.Operation, a.Pattern, a.Server, a.Name, a.Offset
	}
	if a.Kind == domain.ActionEdit {
		oldText, newText := a.OldText, a.NewText
		w.Path, w.Location, w.Create, w.OldText, w.NewText = a.Path, a.Location, a.Create, &oldText, &newText
	}
	return w
}

func decodeAction(w *wireAction, tool string) (domain.Action, error) {
	if err := strayActionFields(w); err != nil {
		return domain.Action{}, err
	}
	a := domain.Action{Kind: w.Kind, Tool: tool}
	switch w.Kind {
	case domain.ActionCommand:
		if w.Command == "" {
			return domain.Action{}, errors.New("a command action without its command")
		}
		a.Command, a.Background = w.Command, w.Background
	case domain.ActionShell:
		if w.Operation == "" || w.ShellID == "" {
			return domain.Action{}, errors.New("a shell action without its operation or id")
		}
		if w.WaitSeconds < 0 {
			return domain.Action{}, fmt.Errorf("a shell action with a negative wait_seconds %d", w.WaitSeconds)
		}
		a.Operation, a.ShellID, a.WaitSeconds = w.Operation, w.ShellID, w.WaitSeconds
	case domain.ActionSkill:
		if w.Skill == "" {
			return domain.Action{}, errors.New("a skill action without its skill")
		}
		a.Skill, a.File = w.Skill, w.File
	case domain.ActionMCP, domain.ActionExtension:
		if w.Server == "" || w.Name == "" || w.Args == "" {
			return domain.Action{}, fmt.Errorf("an %s action without its server, name or arguments", w.Kind)
		}
		a.Server, a.Name, a.Args = w.Server, w.Name, w.Args
	case domain.ActionRead:
		if w.Path == "" || w.Location == "" || w.Offset < 0 || w.Limit < 0 {
			return domain.Action{}, errors.New("a read action without its path or location, or with a negative offset or limit")
		}
		a.Path, a.Location, a.Offset, a.Limit = w.Path, w.Location, w.Offset, w.Limit
	case domain.ActionToolbox:
		if w.Operation == "" || w.Offset < 0 {
			return domain.Action{}, errors.New("a toolbox action without its operation, or with a negative page")
		}
		a.Operation, a.Pattern, a.Server, a.Name, a.Offset = w.Operation, w.Pattern, w.Server, w.Name, w.Offset
	case domain.ActionExplore:
		return decodeExplore(w, a)
	case domain.ActionBuild:
		return decodeBuild(w, a)
	case domain.ActionQuestion:
		return decodeQuestion(w, a)
	case domain.ActionBuildDiff:
		a.Path = w.Path
	case domain.ActionBuildMessage:
		if w.Question == "" {
			return domain.Action{}, errors.New("a build_message action without its question")
		}
		a.Question = w.Question
	case domain.ActionSearch:
		if w.Path == "" || w.Location == "" || w.Pattern == "" && w.Name == "" {
			return domain.Action{}, errors.New("a search action without its path, location, or a pattern or name")
		}
		a.Path, a.Location, a.Pattern, a.Name = w.Path, w.Location, w.Pattern, w.Name
	case domain.ActionEdit:
		if w.Path == "" || w.Location == "" || w.OldText == nil || w.NewText == nil {
			return domain.Action{}, errors.New("an edit action without its path, location, old_text or new_text")
		}
		a.Path, a.Location, a.Create, a.OldText, a.NewText = w.Path, w.Location, w.Create, *w.OldText, *w.NewText
	}
	return a, nil
}

func decodeQuestion(w *wireAction, a domain.Action) (domain.Action, error) {
	if w.Question == "" || w.Choices == nil || len(*w.Choices) == 0 {
		return domain.Action{}, errors.New("a question action without its question or choices")
	}
	for i, c := range *w.Choices {
		if c.Text == "" {
			return domain.Action{}, fmt.Errorf("a question action whose choice %d has no text", i+1)
		}
		a.Choices = append(a.Choices, domain.QuestionChoice{Text: c.Text, Detail: c.Detail})
	}
	a.Question = w.Question
	return a, nil
}

func decodeBuild(w *wireAction, a domain.Action) (domain.Action, error) {
	if w.Question == "" || w.Tasks == nil || len(*w.Tasks) == 0 {
		return domain.Action{}, errors.New("a build action without its task or tasks")
	}
	seen := make(map[string]bool, len(*w.Tasks))
	for i, t := range *w.Tasks {
		if t.ID == "" || t.Task == "" || t.DoneWhen == "" || seen[t.ID] {
			return domain.Action{}, fmt.Errorf("a build action whose task %d has no id, task or done_when, or repeats an id", i+1)
		}
		seen[t.ID] = true
		a.Tasks = append(a.Tasks, domain.HandoffTask{ID: t.ID, Task: t.Task, DoneWhen: t.DoneWhen})
	}
	a.Question, a.Fresh = w.Question, w.Fresh
	return a, nil
}

func strayActionFields(w *wireAction) error {
	rest := *w
	rest.Kind = ""
	switch w.Kind {
	case domain.ActionCommand:
		rest.Command, rest.Background = "", false
	case domain.ActionShell:
		rest.Operation, rest.ShellID, rest.WaitSeconds = "", "", 0
	case domain.ActionSkill:
		rest.Skill, rest.File = "", ""
	case domain.ActionMCP, domain.ActionExtension:
		rest.Server, rest.Name, rest.Args = "", "", ""
	case domain.ActionRead:
		rest.Path, rest.Location, rest.Offset, rest.Limit = "", "", 0, 0
	case domain.ActionSearch:
		rest.Path, rest.Location, rest.Pattern, rest.Name = "", "", "", ""
	case domain.ActionExplore:
		rest.Question, rest.Helper, rest.Operation = "", "", ""
	case domain.ActionToolbox:
		rest.Operation, rest.Pattern, rest.Server, rest.Name, rest.Offset = "", "", "", "", 0
	case domain.ActionEdit:
		rest.Path, rest.Location, rest.Create, rest.OldText, rest.NewText = "", "", false, nil, nil
	case domain.ActionBuild:
		rest.Question, rest.Tasks, rest.Fresh = "", nil, false
	case domain.ActionQuestion:
		rest.Question, rest.Choices = "", nil
	case domain.ActionBuildDiff:
		rest.Path = ""
	case domain.ActionBuildMessage:
		rest.Question = ""
	case domain.ActionNotes, domain.ActionBuildReport:
	default:
		return fmt.Errorf("an action of unknown kind %q", w.Kind)
	}
	if rest != (wireAction{}) {
		return fmt.Errorf("a %s action with a field that only another kind of action has", w.Kind)
	}
	return nil
}

func encodeUsage(u conversation.Usage) *wireUsage {
	return &wireUsage{
		InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, CacheReadTokens: u.CacheReadTokens,
		CacheWrite5mTokens: u.CacheWrite5mTokens, CacheWrite1hTokens: u.CacheWrite1hTokens,
		CostMicroUSD: u.CostMicroUSD, PriceAssumed: u.PriceAssumed, CostUnknown: u.CostUnknown, Estimated: u.Estimated, Compactions: u.Compactions,
		ContextTokens: u.ContextTokens,

		CompactionInputTokens: u.CompactionInputTokens, CompactionOutputTokens: u.CompactionOutputTokens,
		CompactionCacheReadTokens: u.CompactionCacheReadTokens, CompactionCacheWriteTokens: u.CompactionCacheWriteTokens,
	}
}

func decodeUsage(u wireUsage) conversation.Usage {
	return conversation.Usage{
		InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, CacheReadTokens: u.CacheReadTokens,
		CacheWrite5mTokens: u.CacheWrite5mTokens, CacheWrite1hTokens: u.CacheWrite1hTokens,
		CostMicroUSD: u.CostMicroUSD, PriceAssumed: u.PriceAssumed, CostUnknown: u.CostUnknown, Estimated: u.Estimated, Compactions: u.Compactions,
		ContextTokens: u.ContextTokens,

		CompactionInputTokens: u.CompactionInputTokens, CompactionOutputTokens: u.CompactionOutputTokens,
		CompactionCacheReadTokens: u.CompactionCacheReadTokens, CompactionCacheWriteTokens: u.CompactionCacheWriteTokens,
	}
}

func encodeAssistant(w *wireEntry, a domain.Assistant) error {
	w.Blocks = []wireBlock{}
	for _, b := range a.Message.Blocks {
		kind, ok := blockKinds[b.Kind]
		if !ok {
			return fmt.Errorf("unknown block kind %d", b.Kind)
		}
		wb := wireBlock{Kind: kind, Text: b.Text, Provider: b.Provider.Provider, Model: b.Provider.Model}
		switch b.Kind {
		case conversation.BlockToolCall:
			wb.CallID, wb.Name = b.ToolCall.ID, b.ToolCall.Name
			if utf8.Valid(b.ToolCall.Input) {
				wb.Input = string(b.ToolCall.Input)
			} else {
				wb.InputBase64 = b.ToolCall.Input
			}
		case conversation.BlockToolResult:
			wb.CallID, wb.CallResult, wb.IsError = b.ToolResult.CallID, b.ToolResult.Content, b.ToolResult.IsError
		}
		if utf8.Valid(b.Provider.Raw) {
			wb.Raw = string(b.Provider.Raw)
		} else {
			wb.RawBase64 = b.Provider.Raw
		}
		w.Blocks = append(w.Blocks, wb)
	}
	kind, ok := stopKinds[a.Stop.Kind]
	if !ok {
		return fmt.Errorf("unknown stop kind %d", a.Stop.Kind)
	}
	w.Stop = &wireStop{Kind: kind, Raw: a.Stop.Raw, Detail: a.Stop.Detail}
	for _, c := range a.Web {
		ww := wireWeb{ID: c.ID, Kind: c.Kind.String(), Error: c.Error, CostMicroUSD: c.CostMicroUSD}
		switch c.Kind {
		case conversation.WebSearch:
			ww.Query = c.Target
		case conversation.WebFetch:
			ww.URL = c.Target
		default:
			return fmt.Errorf("unknown web call kind %d", c.Kind)
		}
		w.Web = append(w.Web, ww)
	}
	u := a.Usage
	w.Usage = encodeUsage(u)
	w.Disposition = dispositionKept
	if !a.Kept {
		w.Disposition, w.Reason = dispositionDrop, string(a.Discard)
	}
	return nil
}

func encodeResult(r domain.Result) (*wireResult, error) {
	images, err := encodeImages(r.Images, "the tool result")
	if err != nil {
		return nil, err
	}
	w := &wireResult{Status: string(r.Status), NotRunReason: r.NotRun, Truncated: r.Truncated, Content: r.Content, IsError: r.IsError, Images: images, Started: r.Started}
	if sent := r.Instructions; len(sent.Folders) > 0 {
		w.Instructions = &wireSent{Folders: sent.Folders, Text: sent.Block}
		for _, f := range sent.Files {
			w.Instructions.Files = append(w.Instructions.Files, wireInstruction{Path: f.Path, Bytes: f.Bytes})
		}
	}
	if r.HasExitCode {
		code := r.ExitCode
		w.ExitCode = &code
	}
	if rep := r.Report; rep != nil {
		w.Report = &wireReport{Outcome: rep.Outcome, Received: rep.Received, SentBack: rep.SentBack, Unchanged: rep.Unchanged, ChangedCount: rep.ChangedCount, EditedOutside: rep.EditedOutside, CallsAfterReport: rep.CallsAfterReport, Tasks: []wireReportedTask{},
			Missing: nonNil(rep.Missing), Unknown: nonNil(rep.Unknown), Repeated: nonNil(rep.Repeated), NoEvidence: nonNil(rep.NoEvidence),
			Decisions: nonNil(rep.Decisions), Found: nonNil(rep.Found), OutsideChanges: nonNil(rep.OutsideChanges)}
		for _, f := range rep.ChangedFiles {
			w.Report.ChangedFiles = append(w.Report.ChangedFiles, wireChangedFile{Path: f.Path, Change: string(f.Change)})
		}
		for _, t := range rep.Tasks {
			w.Report.Tasks = append(w.Report.Tasks, wireReportedTask{ID: t.ID, Status: t.Status, Evidence: t.Evidence})
		}
	}
	return w, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func decodeReport(w *wireReport) (*domain.BuildReport, error) {
	if w == nil {
		return nil, nil
	}
	if w.Outcome != "complete" && w.Outcome != "incomplete" {
		return nil, fmt.Errorf("a build report with the unknown outcome %q", w.Outcome)
	}
	r := &domain.BuildReport{Outcome: w.Outcome, Received: w.Received, SentBack: w.SentBack, Unchanged: w.Unchanged, ChangedCount: w.ChangedCount, EditedOutside: w.EditedOutside, CallsAfterReport: w.CallsAfterReport, Missing: w.Missing, Unknown: w.Unknown, Repeated: w.Repeated,
		NoEvidence: w.NoEvidence, Decisions: w.Decisions, Found: w.Found, OutsideChanges: w.OutsideChanges}
	if w.ChangedCount < len(w.ChangedFiles) || w.ChangedCount > 0 && len(w.ChangedFiles) == 0 {
		return nil, fmt.Errorf("a build report with %d changed files that names %d", w.ChangedCount, len(w.ChangedFiles))
	}
	if w.CallsAfterReport < 0 || w.CallsAfterReport > 0 && !w.Received {
		return nil, fmt.Errorf("a build report, received %t, with %d calls after it", w.Received, w.CallsAfterReport)
	}
	for _, f := range w.ChangedFiles {
		change := domain.FileChange(f.Change)
		if f.Path == "" || change != domain.FileCreated && change != domain.FileChanged && change != domain.FileDeleted {
			return nil, fmt.Errorf("a build report's changed file with the path %q and the change %q", f.Path, f.Change)
		}
		r.ChangedFiles = append(r.ChangedFiles, domain.ChangedFile{Path: f.Path, Change: change})
	}
	for _, t := range w.Tasks {
		if t.ID == "" || (t.Status != "done" && t.Status != "not_done" && t.Status != "blocked") {
			return nil, fmt.Errorf("a build report entry with the id %q and the status %q", t.ID, t.Status)
		}
		r.Tasks = append(r.Tasks, domain.ReportedTask{ID: t.ID, Status: t.Status, Evidence: t.Evidence})
	}
	return r, nil
}

func encodeRecovery(w *wireEntry, e domain.Entry) error {
	r := e.Recovery
	pending := r.Pending
	w.CallID, w.State, w.Pending = e.CallID, string(r.State), &pending
	if r.Launch.PGID != 0 {
		w.PGID, w.StartTime = r.Launch.PGID, formatTime(r.Launch.StartTime)
	}
	w.Identity, w.DecidedBy, w.Choice = r.Identity, r.DecidedBy, string(r.Choice)
	if r.Pending {
		return nil
	}
	w.Snapshot, w.Changed = e.Snapshot, r.Changed
	result, err := encodeResult(r.Result)
	if err != nil {
		return err
	}
	w.Result = result
	return nil
}

type wireRecordHead struct {
	Seq      int64  `json:"seq"`
	ID       string `json:"id"`
	ParentID string `json:"parent_id"`
	Time     string `json:"time"`
	Type     string `json:"type"`
}

func decodeEnvelope(line []byte) (domain.Entry, error) {
	var w wireRecordHead
	if err := json.Unmarshal(line, &w); err != nil {
		return domain.Entry{}, fmt.Errorf("not a valid record: %w", recordProblem(err))
	}
	t, err := parseTime("time", w.Time)
	if err != nil {
		return domain.Entry{}, err
	}
	e := domain.Entry{Seq: w.Seq, ID: w.ID, ParentID: w.ParentID, Time: t, Type: domain.RecordType(w.Type)}
	if !recordTypes[e.Type] {
		return domain.Entry{}, fmt.Errorf("unknown record type %q", w.Type)
	}
	if e.ID == "" {
		return domain.Entry{}, errors.New("the record has no id")
	}
	return e, nil
}

func decodeOlderEntry(line []byte) (domain.Entry, error) {
	if e, err := decodeEntry(line); err == nil {
		return e, nil
	}
	var w wireRecordHead
	if err := json.Unmarshal(line, &w); err != nil {
		return domain.Entry{}, fmt.Errorf("not a valid record: %w", recordProblem(err))
	}
	t, err := parseTime("time", w.Time)
	if err != nil {
		return domain.Entry{}, err
	}
	if w.ID == "" {
		return domain.Entry{}, errors.New("the record has no id")
	}
	if domain.RecordType(w.Type) == domain.RecordUserMessage {
		return domain.Entry{}, errors.New("a user_message record this Zest can't read")
	}
	return domain.Entry{Seq: w.Seq, ID: w.ID, ParentID: w.ParentID, Time: t, Type: domain.RecordType(w.Type)}, nil
}

func decodeEntry(line []byte) (domain.Entry, error) {
	var w wireEntry
	if err := decodeStrict(line, &w); err != nil {
		return domain.Entry{}, fmt.Errorf("not a valid record: %w", recordProblem(err))
	}
	t, err := parseTime("time", w.Time)
	if err != nil {
		return domain.Entry{}, err
	}
	e := domain.Entry{Seq: w.Seq, ID: w.ID, ParentID: w.ParentID, Time: t, RunID: w.RunID, Type: domain.RecordType(w.Type)}
	if !recordTypes[e.Type] {
		return domain.Entry{}, fmt.Errorf("unknown record type %q", w.Type)
	}
	if e.ID == "" {
		return domain.Entry{}, errors.New("the record has no id")
	}
	if e.Type.CallRecord() && w.CallID == "" {
		return domain.Entry{}, fmt.Errorf("a %s record without a call_id", e.Type)
	}
	switch w.Agent {
	case "":
		if w.ParentCall != "" && !e.Type.NestedCallRecord() {
			return domain.Entry{}, fmt.Errorf("a %s record with a parent_call_id", e.Type)
		}
	case domain.AgentBuilder:
		if w.ParentCall == "" {
			return domain.Entry{}, fmt.Errorf("a builder's %s record without the parent_call_id of its build call", e.Type)
		}
	case domain.AgentOfUser:
		if w.ParentCall == "" || !e.Type.NestedCallRecord() {
			return domain.Entry{}, fmt.Errorf("an agent's %s record without a parent_call_id, or of a type that can't have one", e.Type)
		}
	default:
		return domain.Entry{}, fmt.Errorf("a %s record of unknown agent %q", e.Type, w.Agent)
	}
	e.CallID, e.ParentCallID, e.Agent = w.CallID, w.ParentCall, w.Agent
	switch e.Type {
	case domain.RecordUserMessage:
		if w.Text == nil {
			return domain.Entry{}, errors.New("a user_message record without text")
		}
		mode := conversation.Mode(w.Mode)
		if !mode.Valid() {
			return domain.Entry{}, fmt.Errorf("a user_message record with an unknown mode %q", w.Mode)
		}
		if w.Date != "" {
			if _, err := time.Parse(time.DateOnly, w.Date); err != nil {
				return domain.Entry{}, fmt.Errorf("a user_message record with an invalid date %q", w.Date)
			}
		}
		e.Text, e.Typed, e.ByUser, e.Note, e.Date, e.Mode = *w.Text, w.Typed, w.ByUser, w.Note, w.Date, mode
		if w.AllByUser {
			e.ByUser = []string{cmp.Or(e.Typed, e.Text)}
		}
		if w.Delivers != "" && !w.FromZest {
			return domain.Entry{}, errors.New("a user_message record that delivers a build but isn't from Zest")
		}
		e.Delivers = w.Delivers
		e.FromZest, e.Web, e.ShellEnded = w.FromZest, decodeWebAccess(w.WebAccess), w.ShellEnded
		tools, err := decodeTools(w.Tools)
		if err != nil {
			return domain.Entry{}, err
		}
		if slices.Contains(w.ToolsGone, "") {
			return domain.Entry{}, errors.New("a user_message record that removes a tool without a name")
		}
		e.ToolChanges = conversation.ToolChanges{Added: tools, Removed: w.ToolsGone}
		e.Guide = conversation.GuideSent{Skills: w.SkillsHash, Instructions: w.FilesHash}
		images, err := decodeImages(w.Images, "a user_message record")
		if err != nil {
			return domain.Entry{}, err
		}
		e.Images = images
	case domain.RecordAssistantMessage, domain.RecordCompaction:
		a, err := decodeAssistant(w)
		if err != nil {
			return domain.Entry{}, err
		}
		if w.LeftOut < 0 || (w.LeftOut > 0 && (e.Type != domain.RecordCompaction || !a.Kept)) {
			return domain.Entry{}, fmt.Errorf("a %s record with left_out %d", e.Type, w.LeftOut)
		}
		if w.StillSent && w.LeftOut == 0 {
			return domain.Entry{}, fmt.Errorf("a %s record with still_sent and no left_out", e.Type)
		}
		a.LeftOut, a.StillSent = w.LeftOut, w.StillSent
		e.Assistant = a
	case domain.RecordToolRequested:
		if w.Action == nil || w.Action.Kind == "" || w.Tool == "" {
			return domain.Entry{}, errors.New("a tool_requested record without its tool or action")
		}
		e.Tool = w.Tool
		a, err := decodeAction(w.Action, w.Tool)
		if err != nil {
			return domain.Entry{}, err
		}
		e.Action = a
	case domain.RecordToolStarted:
	case domain.RecordForked:
		if w.CallID != "" || (w.Text != nil && *w.Text == "") {
			return domain.Entry{}, errors.New("a forked record that names a tool call or has empty text")
		}
		if w.Text != nil {
			e.Text = *w.Text
		}
	case domain.RecordBuildEnded:
		if w.CallID == "" || w.Text == nil || *w.Text == "" || w.Result == nil || w.Result.Report == nil {
			return domain.Entry{}, errors.New("a build_ended record without its call_id, text, result or report")
		}
		result, err := decodeResult(w.Result)
		if err != nil {
			return domain.Entry{}, err
		}
		e.CallID, e.Text, e.Result = w.CallID, *w.Text, result
		for _, sent := range w.Corrections {
			e.Corrections = append(e.Corrections, domain.Correction(sent))
		}
	case domain.RecordBackgroundEnded:
		if w.CallID == "" || w.RunID == "" {
			return domain.Entry{}, errors.New("a background_ended record without its call_id or run_id")
		}
		e.CallID, e.Snapshot = w.CallID, w.Snapshot
	case domain.RecordSnapshotBefore, domain.RecordSnapshotAfter:
		before := e.Type == domain.RecordSnapshotBefore
		if w.RunID == "" || w.CallID != "" || (before && w.Text == nil) || (!before && (w.NothingRan || w.Continues != "")) || (!before && w.Text != nil && (*w.Text == "" || w.Snapshot != "")) {
			return domain.Entry{}, fmt.Errorf("a %s record without its run_id, with a call_id, or with text it can't have", e.Type)
		}
		if w.Text != nil {
			e.Text = *w.Text
		}
		e.Snapshot, e.Repository, e.NothingRan, e.Continues = w.Snapshot, w.Repository, w.NothingRan, w.Continues
	case domain.RecordUndo:
		if w.Text == nil || w.Undone == "" || w.CallID != "" {
			return domain.Entry{}, errors.New("an undo record without its text or undone_id, or that names a tool call")
		}
		began, err := parseTime("began", w.Began)
		if err != nil {
			return domain.Entry{}, err
		}
		e.Text = *w.Text
		e.Undo = domain.UndoRecord{ID: w.Undone, Began: began, Restored: w.Restored, Removed: w.Removed, BroughtBack: w.BroughtBack, Left: w.Left, Failed: w.Failed, Unchecked: w.Unchecked, NotCovered: w.NotCovered}
	case domain.RecordApprovalResolved:
		if w.Allowed == nil || w.Source == "" {
			return domain.Entry{}, errors.New("an approval_resolved record without allowed or source")
		}
		e.Approval = domain.Approval{Allowed: *w.Allowed, Source: w.Source, Detail: w.Detail, Reason: w.Reason}
	case domain.RecordToolLaunched:
		launch, err := decodeLaunch(w)
		if err != nil {
			return domain.Entry{}, err
		}
		e.Launch = launch
	case domain.RecordEditWriting:
		if w.Before == nil || w.After == "" {
			return domain.Entry{}, errors.New("an edit_writing record without its before_sha256 or after_sha256")
		}
		e.Hashes = domain.EditHashes{Before: *w.Before, After: w.After}
	case domain.RecordModelChanged:
		if problem := conversation.ModelProblem(w.Model); problem != "" {
			return domain.Entry{}, fmt.Errorf("a model_changed record's model %s", problem)
		}
		e.Model = w.Model
	case domain.RecordReadOnlyChanged:
		if w.ReadOnly == nil {
			return domain.Entry{}, errors.New("a read_only_changed record without read_only")
		}
		e.ReadOnly = *w.ReadOnly
	case domain.RecordBuilderChanged:
		if w.Builder == nil {
			return domain.Entry{}, errors.New("a builder_changed record without builder")
		}
		e.Builder = *w.Builder
	case domain.RecordBuilderStarted:
		if w.System == "" || len(w.Tools) == 0 {
			return domain.Entry{}, errors.New("a builder_started record without its system prompt or tools")
		}
		tools, err := decodeTools(w.Tools)
		if err != nil {
			return domain.Entry{}, err
		}
		e.System, e.Tools = w.System, tools
	case domain.RecordEffort:
		if w.Effort == "" {
			return domain.Entry{}, errors.New("an effort record without its effort")
		}
		e.Effort = w.Effort
	case domain.RecordThinkingDropped:
	case domain.RecordToolRejected, domain.RecordNotRun, domain.RecordToolCompleted:
		r, err := decodeResult(w.Result)
		if err != nil {
			return domain.Entry{}, err
		}
		e.Result = r
	case domain.RecordRunCompleted, domain.RecordRunFailed, domain.RecordRunCancelled:
		if w.Reason == "" || w.ExitCode == nil {
			return domain.Entry{}, fmt.Errorf("a %s record without its reason or exit code", e.Type)
		}
		e.End = domain.RunEnd{Reason: w.Reason, Limit: w.Limit, ExitCode: *w.ExitCode, Message: w.Message}
	case domain.RecordRecovery:
		r, err := decodeRecovery(w)
		if err != nil {
			return domain.Entry{}, err
		}
		if (w.Snapshot != "" || w.Changed != nil) && (r.Pending || r.Result.Status != domain.ResultOutcomeUnknown) {
			return domain.Entry{}, errors.New("a recovery record with a snapshot or changed paths whose outcome isn't unknown")
		}
		e.Recovery, e.Snapshot = r, w.Snapshot
		e.Recovery.Changed = w.Changed
	case domain.RecordConfigSnapshot:
		for _, s := range w.Config {
			e.Config = append(e.Config, domain.Setting{Name: s.Name, Value: s.Value})
		}
	case domain.RecordPolicyChanged:
		p, err := decodePolicy(w)
		if err != nil {
			return domain.Entry{}, err
		}
		e.Policy = p
	case domain.RecordHookRun:
		if err := decodeHook(w, &e); err != nil {
			return domain.Entry{}, err
		}
	case domain.RecordExtensionRun:
		if err := decodeExtension(w, &e); err != nil {
			return domain.Entry{}, err
		}
	case domain.RecordExtensionIO:
		if err := decodeDoor(w, &e); err != nil {
			return domain.Entry{}, err
		}
	case domain.RecordHookStarted:
		if err := decodeHookStart(w, &e); err != nil {
			return domain.Entry{}, err
		}
	case domain.RecordOutputLimitContinue, domain.RecordLimitSummary:
		if w.Text == nil || *w.Text == "" || w.CallID != "" {
			return domain.Entry{}, fmt.Errorf("a %s record whose text is missing or empty, or that names a tool call", e.Type)
		}
		e.Text = *w.Text
	case domain.RecordUsage:
		if w.Usage == nil {
			return domain.Entry{}, errors.New("a usage record without its usage")
		}
		e.Usage = decodeUsage(*w.Usage)
	case domain.RecordRequestFailed:
		if w.ErrorKind == "" || w.CallID != "" {
			return domain.Entry{}, errors.New("a request_failed record without its error_kind, or that names a tool call")
		}
		e.Failed = domain.FailedRequest{RequestID: w.RequestID, Kind: w.ErrorKind, Status: w.Status, Message: w.Message}
	case domain.RecordReview:
		if w.Text == nil || !reviewOutcomes[w.Outcome] || w.CallID != "" {
			return domain.Entry{}, errors.New("a review record without its text or a known outcome, or that names a tool call")
		}
		e.Text, e.Review = *w.Text, domain.Review{Outcome: w.Outcome, Path: w.Path, Focus: w.Focus}
	case domain.RecordAgent:
		if w.Text == nil || !reviewOutcomes[w.Outcome] || w.Name == "" || w.Task == "" || w.CallID != "" {
			return domain.Entry{}, errors.New("an agent record without its text, a name, a task or a known outcome, or that names a tool call")
		}
		e.Text, e.AgentRun = *w.Text, domain.AgentRun{Name: w.Name, Task: w.Task, Outcome: w.Outcome}
	case domain.RecordUserCommand:
		if w.Command == "" || w.CallID != "" {
			return domain.Entry{}, errors.New("a user_command record without its command, or that names a tool call")
		}
		r, err := decodeResult(w.Result)
		if err != nil {
			return domain.Entry{}, err
		}
		e.OwnCommand = domain.OwnCommand{Command: w.Command, Result: r}
	}
	return e, nil
}

func encodePolicy(w *wireEntry, p domain.Policy) {
	allow := make([]wireAllow, 0, len(p.Allowlist))
	for _, a := range p.Allowlist {
		allow = append(allow, wireAllow{Words: a.Words, Prefix: a.Prefix})
	}
	autopilot := p.Autopilot
	w.Trigger, w.Allow, w.Autopilot = p.Trigger, &allow, &autopilot
	if len(p.Added.Words) > 0 {
		w.Added = &wireAllow{Words: p.Added.Words, Prefix: p.Added.Prefix}
	}
	w.MCPTools, w.AddedMCP = p.MCPTools, p.AddedMCPTool
	w.ExtTools, w.AddedExt = p.ExtensionTools, p.AddedExtensionTool
	w.AskKinds = p.AskKinds
}

func decodePolicy(w wireEntry) (domain.Policy, error) {
	if !policyTriggers[w.Trigger] {
		return domain.Policy{}, fmt.Errorf("a policy_changed record with an unknown trigger %q", w.Trigger)
	}
	if w.Allow == nil || w.Autopilot == nil {
		return domain.Policy{}, errors.New("a policy_changed record without allow or autopilot")
	}
	added := 0
	for _, set := range []bool{w.Added != nil, w.AddedMCP != "", w.AddedExt != ""} {
		if set {
			added++
		}
	}
	if (added > 0) != (w.Trigger == "always_allow") || added > 1 {
		return domain.Policy{}, errors.New("a policy_changed record has one of added, added_mcp_tool and added_extension_tool only when its trigger is always_allow, and always then")
	}
	if w.AddedMCP != "" && !slices.Contains(w.MCPTools, w.AddedMCP) {
		return domain.Policy{}, errors.New("a policy_changed record whose added_mcp_tool isn't in its allow_mcp_tools")
	}
	if w.AddedExt != "" && !slices.Contains(w.ExtTools, w.AddedExt) {
		return domain.Policy{}, errors.New("a policy_changed record whose added_extension_tool isn't in its allow_extension_tools")
	}
	p := domain.Policy{Trigger: w.Trigger, Autopilot: *w.Autopilot, Allowlist: []domain.AllowEntry{}, MCPTools: w.MCPTools, AddedMCPTool: w.AddedMCP, ExtensionTools: w.ExtTools, AddedExtensionTool: w.AddedExt, AskKinds: w.AskKinds}
	for _, a := range *w.Allow {
		if len(a.Words) == 0 {
			return domain.Policy{}, errors.New("a policy_changed record with an allowlist entry without words")
		}
		p.Allowlist = append(p.Allowlist, domain.AllowEntry{Words: a.Words, Prefix: a.Prefix})
	}
	if w.Added != nil {
		if len(w.Added.Words) == 0 {
			return domain.Policy{}, errors.New("a policy_changed record whose added entry has no words")
		}
		p.Added = domain.AllowEntry{Words: w.Added.Words, Prefix: w.Added.Prefix}
	}
	return p, nil
}

func decodeAssistant(w wireEntry) (domain.Assistant, error) {
	if w.Stop == nil {
		return domain.Assistant{}, errors.New("an assistant_message record without its stop reason")
	}
	stop, ok := stopKindsByName[w.Stop.Kind]
	if !ok {
		return domain.Assistant{}, fmt.Errorf("unknown stop kind %q", w.Stop.Kind)
	}
	a := domain.Assistant{Stop: conversation.StopReason{Kind: stop, Raw: w.Stop.Raw, Detail: w.Stop.Detail}}
	switch w.Disposition {
	case dispositionKept:
		a.Kept = true
	case dispositionDrop:
		a.Discard = domain.DiscardReason(w.Reason)
		if !discardReasons[a.Discard] {
			return domain.Assistant{}, fmt.Errorf("unknown discard reason %q", w.Reason)
		}
	default:
		return domain.Assistant{}, fmt.Errorf("unknown disposition %q", w.Disposition)
	}
	if w.Usage != nil {
		a.Usage = decodeUsage(*w.Usage)
	}
	for _, ww := range w.Web {
		c, err := decodeWeb(ww)
		if err != nil {
			return domain.Assistant{}, err
		}
		a.Web = append(a.Web, c)
	}
	a.Message.Role = conversation.RoleAssistant
	for _, wb := range w.Blocks {
		kind, ok := blockKindsByName[wb.Kind]
		if !ok {
			return domain.Assistant{}, fmt.Errorf("unknown block kind %q", wb.Kind)
		}
		b := conversation.Block{Kind: kind, Text: wb.Text, Provider: conversation.ProviderData{Provider: wb.Provider, Model: wb.Model}}
		switch {
		case wb.Raw != "":
			b.Provider.Raw = []byte(wb.Raw)
		case len(wb.RawBase64) > 0:
			b.Provider.Raw = wb.RawBase64
		}
		switch kind {
		case conversation.BlockToolCall:
			if wb.CallID == "" || wb.Name == "" {
				return domain.Assistant{}, errors.New("a tool_call block without its call_id or name")
			}
			input := []byte(wb.Input)
			if len(wb.InputBase64) > 0 {
				input = wb.InputBase64
			}
			b.ToolCall = conversation.ToolCall{ID: wb.CallID, Name: wb.Name, Input: input}
		case conversation.BlockToolResult:
			b.ToolResult = conversation.ToolResult{CallID: wb.CallID, Content: wb.CallResult, IsError: wb.IsError}
		}
		a.Message.Blocks = append(a.Message.Blocks, b)
	}
	return a, nil
}

func decodeWeb(w wireWeb) (conversation.WebCall, error) {
	c := conversation.WebCall{ID: w.ID, Error: w.Error, CostMicroUSD: w.CostMicroUSD}
	switch {
	case w.Kind == conversation.WebSearch.String() && w.URL == "":
		c.Kind, c.Target = conversation.WebSearch, w.Query
	case w.Kind == conversation.WebFetch.String() && w.Query == "":
		c.Kind, c.Target = conversation.WebFetch, w.URL
	default:
		return c, fmt.Errorf("a web call of kind %q must be a search without a URL or a fetch without a query", w.Kind)
	}
	if c.CostMicroUSD < 0 {
		return c, fmt.Errorf("a web call has a negative cost %d", c.CostMicroUSD)
	}
	return c, nil
}

func decodeLaunch(w wireEntry) (domain.Launch, error) {
	if w.PGID <= 1 {
		return domain.Launch{}, fmt.Errorf("process group %d is not valid", w.PGID)
	}
	start, err := parseTime("start_time", w.StartTime)
	if err != nil {
		return domain.Launch{}, err
	}
	return domain.Launch{PGID: w.PGID, StartTime: start}, nil
}

func decodeResult(w *wireResult) (domain.Result, error) {
	if w == nil {
		return domain.Result{}, errors.New("the record has no result")
	}
	status := domain.ResultStatus(w.Status)
	if !resultStatuses[status] {
		return domain.Result{}, fmt.Errorf("unknown result status %q", w.Status)
	}
	images, err := decodeImages(w.Images, "a tool result")
	if err != nil {
		return domain.Result{}, err
	}
	r := domain.Result{Status: status, NotRun: w.NotRunReason, Truncated: w.Truncated, Content: w.Content, IsError: w.IsError, Images: images, Started: w.Started}
	if w.ExitCode != nil {
		r.ExitCode, r.HasExitCode = *w.ExitCode, true
	}
	if w.Instructions != nil {
		sent, err := decodeSent(*w.Instructions)
		if err != nil {
			return domain.Result{}, err
		}
		r.Instructions = sent
	}
	if r.Report, err = decodeReport(w.Report); err != nil {
		return domain.Result{}, err
	}
	return r, nil
}

func decodeSent(w wireSent) (domain.InstructionsSent, error) {
	if len(w.Folders) == 0 {
		return domain.InstructionsSent{}, errors.New("the result's instructions name no folder")
	}
	for _, f := range w.Folders {
		if f == "" || path.IsAbs(f) || path.Clean(f) != f || f == ".." || strings.HasPrefix(f, "../") {
			return domain.InstructionsSent{}, fmt.Errorf("the result's instructions name the folder %q, which isn't a folder below the session root", f)
		}
	}
	if (len(w.Files) == 0) != (w.Text == "") {
		return domain.InstructionsSent{}, errors.New("the result's instructions must have both files and text, or neither")
	}
	sent := domain.InstructionsSent{Folders: w.Folders, Block: w.Text}
	for _, f := range w.Files {
		if f.Path == "" || f.Bytes < 0 {
			return domain.InstructionsSent{}, fmt.Errorf("the result's instructions name a file %q of %d bytes", f.Path, f.Bytes)
		}
		sent.Files = append(sent.Files, domain.InstructionFile{Path: f.Path, Bytes: f.Bytes})
	}
	return sent, nil
}

func decodeRecovery(w wireEntry) (domain.Recovery, error) {
	state := domain.CallState(w.State)
	if !callStates[state] || w.Pending == nil {
		return domain.Recovery{}, errors.New("a recovery record without a known state or pending flag")
	}
	r := domain.Recovery{State: state, Pending: *w.Pending, Identity: w.Identity, DecidedBy: w.DecidedBy, Choice: domain.RecoveryChoice(w.Choice)}
	if w.PGID != 0 {
		launch, err := decodeLaunch(w)
		if err != nil {
			return domain.Recovery{}, err
		}
		r.Launch = launch
	}
	if r.Pending {
		if w.Result != nil {
			return domain.Recovery{}, errors.New("a pending recovery record with a result")
		}
		return r, nil
	}
	result, err := decodeResult(w.Result)
	if err != nil {
		return domain.Recovery{}, err
	}
	r.Result = result
	return r, nil
}

func decodeExplore(w *wireAction, a domain.Action) (domain.Action, error) {
	switch w.Operation {
	case "":
	case domain.HelperFollowUp, domain.HelperClose:
		if w.Helper == "" {
			return domain.Action{}, fmt.Errorf("an explore %s action without its helper", w.Operation)
		}
	default:
		return domain.Action{}, fmt.Errorf("an explore action with an unknown operation %q", w.Operation)
	}
	if (w.Question == "") != (w.Operation == domain.HelperClose) {
		return domain.Action{}, errors.New("an explore action without its question, or a close with one")
	}
	a.Question, a.Helper, a.Operation = w.Question, w.Helper, w.Operation
	return a, nil
}
