package anthropic

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

type malformedError struct {
	msg string
}

func (e *malformedError) Error() string {
	return e.msg
}

func malformed(format string, args ...any) error {
	return &malformedError{msg: fmt.Sprintf(format, args...)}
}

type streamErrorEvent struct {
	errType string
	message string
}

func (e *streamErrorEvent) Error() string {
	switch {
	case e.message == "" && e.errType == "":
		return "no reason given"
	case e.message == "":
		return e.errType
	case e.errType == "":
		return e.message
	}
	return e.errType + ": " + e.message
}

type apiCacheCreation struct {
	Ephemeral5m *int64 `json:"ephemeral_5m_input_tokens"`
	Ephemeral1h *int64 `json:"ephemeral_1h_input_tokens"`
}

type apiIteration struct {
	Type                     string `json:"type"`
	InputTokens              int64  `json:"input_tokens"`
	OutputTokens             int64  `json:"output_tokens"`
	CacheReadInputTokens     int64  `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int64  `json:"cache_creation_input_tokens"`
}

type apiUsage struct {
	InputTokens              *int64            `json:"input_tokens"`
	OutputTokens             *int64            `json:"output_tokens"`
	CacheReadInputTokens     *int64            `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *int64            `json:"cache_creation_input_tokens"`
	CacheCreation            *apiCacheCreation `json:"cache_creation"`
	Iterations               *[]apiIteration   `json:"iterations"`
}

type messageStartEvent struct {
	Message struct {
		ID      string           `json:"id"`
		Model   string           `json:"model"`
		Content []jsontext.Value `json:"content"`
		Usage   *apiUsage        `json:"usage"`
	} `json:"message"`
}

type blockStartEvent struct {
	Index        *int           `json:"index"`
	ContentBlock jsontext.Value `json:"content_block"`
}

type blockDeltaEvent struct {
	Type  string     `json:"type"`
	Index *int       `json:"index"`
	Delta deltaUnion `json:"delta"`
}

type deltaUnion struct {
	Type        string         `json:"type"`
	Text        string         `json:"text"`
	PartialJSON string         `json:"partial_json"`
	Thinking    string         `json:"thinking"`
	Signature   string         `json:"signature"`
	Citation    jsontext.Value `json:"citation"`
}

type rawDeltaEvent struct {
	Index *int           `json:"index"`
	Delta jsontext.Value `json:"delta"`
}

var deltaBlockTypes = map[string]string{
	"text_delta":       "text",
	"citations_delta":  "text",
	"input_json_delta": "tool_use",
	"thinking_delta":   "thinking",
	"signature_delta":  "thinking",
	"compaction_delta": "compaction",
}

type blockStopEvent struct {
	Index *int `json:"index"`
}

type stopDetails struct {
	Category    *string `json:"category"`
	Explanation *string `json:"explanation"`
}

type messageDeltaEvent struct {
	Delta struct {
		StopReason  *string      `json:"stop_reason"`
		StopDetails *stopDetails `json:"stop_details"`
	} `json:"delta"`
	Usage *apiUsage `json:"usage"`
}

type errorEvent struct {
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

type usageState struct {
	input, output, cacheRead, cacheCreation int64
	write5m, write1h                        int64
	breakdown                               bool
	compaction                              apiIteration
	compactions                             int64
	reply                                   apiIteration
	inputSeen, outputSeen                   bool
}

func (u *usageState) merge(a *apiUsage) {
	if a == nil {
		return
	}
	u.inputSeen = u.inputSeen || a.InputTokens != nil
	u.outputSeen = u.outputSeen || a.OutputTokens != nil
	setIf(&u.input, a.InputTokens)
	setIf(&u.output, a.OutputTokens)
	setIf(&u.cacheRead, a.CacheReadInputTokens)
	setIf(&u.cacheCreation, a.CacheCreationInputTokens)
	if c := a.CacheCreation; c != nil && (c.Ephemeral5m != nil || c.Ephemeral1h != nil) {
		u.breakdown = true
		setIf(&u.write5m, c.Ephemeral5m)
		setIf(&u.write1h, c.Ephemeral1h)
	}
	if a.Iterations != nil {
		u.compaction, u.compactions, u.reply = apiIteration{}, 0, apiIteration{}
		for _, it := range *a.Iterations {
			if it.Type == "message" {
				u.reply = it
			}
			if it.Type != "compaction" {
				continue
			}
			u.compactions++
			u.compaction.InputTokens += max(it.InputTokens, 0)
			u.compaction.OutputTokens += max(it.OutputTokens, 0)
			u.compaction.CacheReadInputTokens += max(it.CacheReadInputTokens, 0)
			u.compaction.CacheCreationInputTokens += max(it.CacheCreationInputTokens, 0)
		}
	}
}

func setIf(dst *int64, v *int64) {
	if v != nil {
		*dst = *v
	}
}

func (u *usageState) usage() domain.Usage {
	out := domain.Usage{
		InputTokens:     u.input,
		OutputTokens:    u.output,
		CacheReadTokens: u.cacheRead,
	}
	if u.breakdown {
		out.CacheWrite5mTokens = u.write5m
		out.CacheWrite1hTokens = u.write1h
	} else {
		out.CacheWrite5mTokens = u.cacheCreation
	}
	if u.compactions > 0 {
		out.ContextTokens = max(u.reply.InputTokens, 0) + max(u.reply.CacheReadInputTokens, 0) + max(u.reply.CacheCreationInputTokens, 0) + max(u.reply.OutputTokens, 0)
	}
	out.InputTokens += u.compaction.InputTokens
	out.OutputTokens += u.compaction.OutputTokens
	out.CacheReadTokens += u.compaction.CacheReadInputTokens
	out.Compactions = u.compactions
	if u.compactions > 0 {
		out.CompactionInputTokens = u.compaction.InputTokens
		out.CompactionOutputTokens = u.compaction.OutputTokens
		out.CompactionCacheReadTokens = u.compaction.CacheReadInputTokens
		out.CompactionCacheWriteTokens = u.compaction.CacheCreationInputTokens
	}
	return out
}

type blockState struct {
	typ        string
	start      object
	text       strings.Builder
	thinking   strings.Builder
	signature  *string
	input      bytes.Buffer
	citations  []jsontext.Value
	fields     object
	gotDeltas  bool
	stopped    bool
	finalBlock domain.Block
}

type assembler struct {
	onText        domain.OnText
	clean         func(id string) string
	started       bool
	stopped       bool
	id            string
	model         string
	usage         usageState
	stopReason    *string
	stopDetails   *stopDetails
	blocks        []*blockState
	textForwarded bool
	deltaBytes    int64
	callIDs       map[string]bool
	web           webTracker
}

func (a *assembler) handle(ev sseEvent) error {
	if ev.name == "content_block_delta" && a.started {
		var e blockDeltaEvent
		if err := json.Unmarshal(ev.data, &e); err == nil && (e.Type == "" || e.Type == ev.name) {
			return a.applyBlockDelta(e, ev.data)
		}
	}
	var env struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(ev.data, &env); err != nil {
		return malformed("a stream event can't be read: %s", wire.JSONProblem(err))
	}
	if ev.name != "" && env.Type != "" && ev.name != env.Type {
		return malformed("event %q carries data of type %q", ev.name, env.Type)
	}
	kind := env.Type
	if kind == "" {
		kind = ev.name
	}
	switch kind {
	case "ping":
		return nil
	case "error":
		var e errorEvent
		if err := json.Unmarshal(ev.data, &e); err != nil {
			return malformed("an error event isn't valid: %s", wire.JSONProblem(err))
		}
		return &streamErrorEvent{errType: e.Error.Type, message: e.Error.Message}
	case "message_start":
		return a.messageStart(ev.data)
	case "content_block_start", "content_block_delta", "content_block_stop", "message_delta", "message_stop":
		if !a.started {
			return malformed("%s arrived before message_start", kind)
		}
	default:
		return nil
	}
	switch kind {
	case "content_block_start":
		return a.blockStart(ev.data)
	case "content_block_delta":
		return a.blockDelta(ev.data)
	case "content_block_stop":
		return a.blockStop(ev.data)
	case "message_delta":
		return a.messageDelta(ev.data)
	default:
		return a.messageStop()
	}
}

func (a *assembler) messageStart(data []byte) error {
	if a.started {
		return malformed("a second message_start arrived")
	}
	var e messageStartEvent
	if err := json.Unmarshal(data, &e); err != nil {
		return malformed("message_start isn't valid: %s", wire.JSONProblem(err))
	}
	if len(e.Message.Content) != 0 {
		return malformed("message_start carries content")
	}
	a.started = true
	a.id, a.model = a.clean(e.Message.ID), a.clean(e.Message.Model)
	a.usage.merge(e.Message.Usage)
	return nil
}

func (a *assembler) blockStart(data []byte) error {
	var e blockStartEvent
	if err := json.Unmarshal(data, &e); err != nil {
		return malformed("content_block_start isn't valid: %s", wire.JSONProblem(err))
	}
	if e.Index == nil || *e.Index != len(a.blocks) {
		return malformed("content_block_start has index %s, expected %d", indexText(e.Index), len(a.blocks))
	}
	obj, err := decodeObject(e.ContentBlock)
	if err != nil {
		return malformed("content block %d is not a JSON object: %v", *e.Index, err)
	}
	typ, err := obj.str("type")
	if err != nil || typ == "" {
		return malformed("content block %d has no type", *e.Index)
	}
	a.blocks = append(a.blocks, &blockState{typ: typ, start: obj})
	if typ != "text" && a.onText != nil {
		a.onText(domain.TextDelta{Apart: true})
	}
	return nil
}

func (a *assembler) openBlock(index *int, event string) (*blockState, error) {
	if index == nil || *index < 0 || *index >= len(a.blocks) {
		return nil, malformed("%s for block %s, which was never started", event, indexText(index))
	}
	b := a.blocks[*index]
	if b.stopped {
		return nil, malformed("%s for block %d, which already stopped", event, *index)
	}
	return b, nil
}

func (a *assembler) blockDelta(data []byte) error {
	var raw rawDeltaEvent
	if err := json.Unmarshal(data, &raw); err != nil {
		return malformed("content_block_delta isn't valid: %s", wire.JSONProblem(err))
	}
	var e blockDeltaEvent
	if err := json.Unmarshal(data, &e); err != nil {
		return a.badDelta(raw, err)
	}
	return a.applyBlockDelta(e, data)
}

func (a *assembler) badDelta(raw rawDeltaEvent, err error) error {
	b, oerr := a.openBlock(raw.Index, "content_block_delta")
	if oerr != nil {
		return oerr
	}
	var head struct {
		Type string `json:"type"`
	}
	if herr := json.Unmarshal(raw.Delta, &head); herr != nil {
		return malformed("block %d: the delta isn't valid: %s", *raw.Index, wire.JSONProblem(herr))
	}
	if ferr := deltaFits(head.Type, b.typ); ferr != nil {
		err = ferr
	}
	return malformed("block %d: %s", *raw.Index, wire.JSONProblem(err))
}

func deltaFits(deltaType, blockType string) error {
	want, known := deltaBlockTypes[deltaType]
	if !known {
		return fmt.Errorf("unknown delta type %q", deltaType)
	}
	if want != blockType && (deltaType != "input_json_delta" || blockType != serverToolUseBlock) {
		return fmt.Errorf("a %s can't apply to a %q block", deltaType, blockType)
	}
	return nil
}

func (a *assembler) applyBlockDelta(e blockDeltaEvent, data []byte) error {
	b, err := a.openBlock(e.Index, "content_block_delta")
	if err != nil {
		return err
	}
	if err := a.applyDelta(b, e.Delta, data); err != nil {
		return malformed("block %d: %s", *e.Index, wire.JSONProblem(err))
	}
	b.gotDeltas = true
	return nil
}

func (a *assembler) applyDelta(b *blockState, d deltaUnion, data []byte) error {
	if err := deltaFits(d.Type, b.typ); err != nil {
		return err
	}
	switch d.Type {
	case "text_delta":
		b.text.WriteString(d.Text)
		a.deltaBytes += int64(len(d.Text))
		if d.Text != "" && a.onText != nil {
			a.textForwarded = true
			a.onText(domain.TextDelta{Text: d.Text})
		}
	case "citations_delta":
		if d.Citation.Kind() != '{' {
			return errors.New("a citation is not a JSON object")
		}
		b.citations = append(b.citations, d.Citation.Clone())
	case "input_json_delta":
		b.input.WriteString(d.PartialJSON)
		a.deltaBytes += int64(len(d.PartialJSON))
	case "thinking_delta":
		b.thinking.WriteString(d.Thinking)
		a.deltaBytes += int64(len(d.Thinking))
	case "signature_delta":
		b.signature = &d.Signature
	case "compaction_delta":
		var raw rawDeltaEvent
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		obj, err := decodeObject(raw.Delta)
		if err != nil {
			return err
		}
		for _, m := range obj {
			if m.name != "type" {
				b.fields = b.fields.set(m.name, m.value)
				a.deltaBytes += int64(len(m.value))
			}
		}
	}
	return nil
}

func (a *assembler) blockStop(data []byte) error {
	var e blockStopEvent
	if err := json.Unmarshal(data, &e); err != nil {
		return malformed("content_block_stop isn't valid: %s", wire.JSONProblem(err))
	}
	b, err := a.openBlock(e.Index, "content_block_stop")
	if err != nil {
		return err
	}
	block, err := b.finish()
	if err != nil {
		return malformed("block %d: %s", *e.Index, wire.JSONProblem(err))
	}
	if block.Kind == domain.BlockToolCall {
		if a.callIDs[block.ToolCall.ID] {
			return malformed("block %d repeats tool call ID %q", *e.Index, block.ToolCall.ID)
		}
		if a.callIDs == nil {
			a.callIDs = map[string]bool{}
		}
		a.callIDs[block.ToolCall.ID] = true
	}
	b.finalBlock = block
	b.stopped = true
	call, ok, err := a.web.see(block.Provider.Raw)
	if err != nil {
		return malformed("block %d: %s", *e.Index, wire.JSONProblem(err))
	}
	if ok && a.onText != nil {
		a.onText(domain.TextDelta{Web: call})
	}
	return nil
}

func (b *blockState) finish() (domain.Block, error) {
	obj := b.start
	out := domain.Block{Kind: domain.BlockOpaque}
	switch b.typ {
	case "text":
		base, err := obj.str("text")
		if err != nil {
			return out, err
		}
		text := base + b.text.String()
		v, err := stringValue(text)
		if err != nil {
			return out, err
		}
		obj = obj.set("text", v)
		if len(b.citations) > 0 {
			cites, err := appendCitations(obj, b.citations)
			if err != nil {
				return out, err
			}
			obj = obj.set("citations", cites)
		}
		out = domain.Block{Kind: domain.BlockText, Text: text}
	case "thinking":
		base, err := obj.str("thinking")
		if err != nil {
			return out, err
		}
		v, err := stringValue(base + b.thinking.String())
		if err != nil {
			return out, err
		}
		obj = obj.set("thinking", v)
		if b.signature != nil {
			sig, err := stringValue(*b.signature)
			if err != nil {
				return out, err
			}
			obj = obj.set("signature", sig)
		}
	case "compaction":
		for _, m := range b.fields {
			obj = obj.set(m.name, m.value)
		}
	case serverToolUseBlock:
		if b.input.Len() > 0 {
			input := jsontext.Value(bytes.Clone(b.input.Bytes()))
			if !input.IsValid() {
				return out, errors.New("a server_tool_use block's input isn't valid JSON")
			}
			obj = obj.set("input", input)
		}
	case "tool_use":
		call, raw, err := b.toolCall(obj)
		if err != nil {
			return out, err
		}
		obj = raw
		out = domain.Block{Kind: domain.BlockToolCall, ToolCall: call}
	}
	encoded, err := obj.encode()
	if err != nil {
		return out, err
	}
	out.Provider = domain.ProviderData{Provider: providerName, Raw: []byte(encoded)}
	return out, nil
}

func (b *blockState) toolCall(obj object) (domain.ToolCall, object, error) {
	id, err := obj.str("id")
	if err != nil || id == "" {
		return domain.ToolCall{}, nil, errors.New("a tool_use block has no id")
	}
	name, err := obj.str("name")
	if err != nil || name == "" {
		return domain.ToolCall{}, nil, errors.New("a tool_use block has no name")
	}
	input := bytes.Clone(b.input.Bytes())
	if len(input) == 0 {
		input = []byte("{}")
		if start, ok := obj.get("input"); ok {
			input = bytes.Clone(start)
		}
		return domain.ToolCall{ID: id, Name: name, Input: input}, obj, nil
	}
	rawInput := jsontext.Value(input)
	if !rawInput.IsValid() {
		wrapped, err := invalidInputValue(string(input))
		if err != nil {
			return domain.ToolCall{}, nil, err
		}
		rawInput = wrapped
	}
	return domain.ToolCall{ID: id, Name: name, Input: input}, obj.set("input", bytes.Clone(rawInput)), nil
}

func invalidInputValue(text string) (jsontext.Value, error) {
	v, err := stringValue(text)
	if err != nil {
		return nil, err
	}
	return object{{name: "INVALID_JSON", value: v}}.encode()
}

func appendCitations(obj object, extra []jsontext.Value) (jsontext.Value, error) {
	var list []jsontext.Value
	if v, ok := obj.get("citations"); ok && v.Kind() != 'n' {
		if err := json.Unmarshal(v, &list); err != nil {
			return nil, errors.New("citations isn't a list")
		}
	}
	list = append(list, extra...)
	out, err := json.Marshal(list, wireOptions)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (a *assembler) messageDelta(data []byte) error {
	var e messageDeltaEvent
	if err := json.Unmarshal(data, &e); err != nil {
		return malformed("message_delta isn't valid: %s", wire.JSONProblem(err))
	}
	if e.Delta.StopReason != nil {
		a.stopReason = e.Delta.StopReason
	}
	if e.Delta.StopDetails != nil {
		a.stopDetails = e.Delta.StopDetails
	}
	a.usage.merge(e.Usage)
	return nil
}

func (a *assembler) messageStop() error {
	for i, b := range a.blocks {
		if !b.stopped {
			return malformed("message_stop arrived while block %d was still open", i)
		}
	}
	if a.stopReason == nil || *a.stopReason == "" {
		return malformed("message_stop arrived without a stop reason")
	}
	a.stopped = true
	return nil
}

func (a *assembler) message() domain.Message {
	msg := domain.Message{Role: domain.RoleAssistant}
	for _, b := range a.blocks {
		msg.Blocks = append(msg.Blocks, b.finalBlock)
	}
	return msg
}

func (a *assembler) stop() domain.StopReason {
	raw := *a.stopReason
	stop := domain.StopReason{Raw: raw}
	switch raw {
	case "end_turn", "stop_sequence":
		stop.Kind = domain.StopFinished
	case "tool_use":
		stop.Kind = domain.StopToolUse
	case "max_tokens":
		stop.Kind = domain.StopOutputLimit
	case "model_context_window_exceeded":
		stop.Kind = domain.StopContextLimit
	case "pause_turn":
		stop.Kind = domain.StopPaused
	case "refusal":
		stop.Kind = domain.StopRefused
		stop.Detail = refusalDetail(a.stopDetails)
	default:
		stop.Kind = domain.StopUnexpected
	}
	return stop
}

func refusalDetail(d *stopDetails) string {
	if d == nil {
		return ""
	}
	var parts []string
	if d.Category != nil && *d.Category != "" {
		parts = append(parts, *d.Category)
	}
	if d.Explanation != nil && *d.Explanation != "" {
		parts = append(parts, *d.Explanation)
	}
	return strings.Join(parts, ": ")
}

func (a *assembler) finalUsage(requestBytes int) domain.Usage {
	u := a.usage.usage()
	if !a.usage.inputSeen {
		u.InputTokens, u.Estimated = int64(requestBytes+3)/4, true
	}
	if !a.usage.outputSeen {
		u.OutputTokens, u.Estimated = (a.deltaBytes+3)/4, true
	}
	return u
}

func (a *assembler) estimatedUsage() domain.Usage {
	u := a.usage.usage()
	u.OutputTokens = max(u.OutputTokens, (a.deltaBytes+3)/4)
	u.Estimated = true
	return u
}

func indexText(i *int) string {
	if i == nil {
		return "(missing)"
	}
	return fmt.Sprint(*i)
}
