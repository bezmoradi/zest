package gemini

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	statusCompleted      = "completed"
	statusRequiresAction = "requires_action"
	statusIncomplete     = "incomplete"
	statusOverBudget     = "budget_exceeded"
	statusFailed         = "failed"
	statusCancelled      = "cancelled"
	statusInProgress     = "in_progress"
)

var errBrokenCall = errors.New("the model wrote a tool call Zest can't read")

type streamEvent struct {
	Type        string          `json:"event_type"`
	Index       int             `json:"index"`
	Step        jsontext.Value  `json:"step"`
	Delta       stepDelta       `json:"delta"`
	Usage       *apiUsage       `json:"usage"`
	Interaction *apiInteraction `json:"interaction"`
	Error       *apiError       `json:"error"`
}

type stepDelta struct {
	Type      string         `json:"type"`
	Text      string         `json:"text"`
	Arguments string         `json:"arguments"`
	Signature string         `json:"signature"`
	Content   jsontext.Value `json:"content"`
}

type apiInteraction struct {
	ID     string    `json:"id"`
	Model  string    `json:"model"`
	Status string    `json:"status"`
	Usage  *apiUsage `json:"usage"`
	Error  *apiError `json:"error"`
}

type apiUsage struct {
	Input   int64 `json:"total_input_tokens"`
	Cached  int64 `json:"total_cached_tokens"`
	Output  int64 `json:"total_output_tokens"`
	Thought int64 `json:"total_thought_tokens"`
}

func (u apiUsage) tokens() domain.Usage {
	input, thought := max(u.Input, 0), max(u.Thought, 0)
	cached := min(max(u.Cached, 0), input)
	return domain.Usage{InputTokens: input - cached, CacheReadTokens: cached, OutputTokens: max(u.Output, 0) + thought, ReasoningTokens: thought}
}

type step struct {
	kind      string
	fields    map[string]jsontext.Value
	parts     []map[string]jsontext.Value
	summary   []jsontext.Value
	text      strings.Builder
	arguments strings.Builder
	signature strings.Builder
}

type answer struct {
	model     string
	clean     func(id string) string
	id        string
	steps     map[int]*step
	order     []int
	usage     *apiUsage
	status    string
	failure   *failure
	received  int64
	forwarded bool
}

func (s *answer) add(data []byte, onText domain.OnText) error {
	var event streamEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return errors.New("a stream event can't be read: " + wire.JSONProblem(err))
	}
	if event.Usage != nil {
		s.usage = event.Usage
	}
	if event.Interaction != nil {
		s.identify(*event.Interaction)
	}
	switch event.Type {
	case "step.start":
		return s.start(event.Index, event.Step, onText)
	case "step.delta":
		return s.extend(event.Index, event.Delta, onText)
	case "interaction.completed":
		if event.Interaction == nil {
			return errors.New("the stream's last event is missing its interaction")
		}
		s.status = event.Interaction.Status
		if said := event.Interaction.Error; said != nil {
			f := said.failure(0)
			s.failure = &f
		}
	case "error":
		f := failure{status: statusOfCode["api_error"]}
		if event.Error != nil {
			f = event.Error.failure(0)
		}
		s.failure = &f
	}
	return nil
}

func (s *answer) identify(i apiInteraction) {
	if i.Model != "" {
		s.model = s.clean(i.Model)
	}
	if i.ID != "" {
		s.id = s.clean(i.ID)
	}
	if i.Usage != nil {
		s.usage = i.Usage
	}
}

func (s *answer) ended() bool {
	return s.status != "" || s.failure != nil
}

func (s *answer) start(index int, raw jsontext.Value, onText domain.OnText) error {
	if s.steps[index] != nil {
		return fmt.Errorf("the stream starts its step %d twice", index)
	}
	st := &step{}
	if err := json.Unmarshal(raw, &st.fields); err != nil {
		return errors.New("a step of the stream can't be read: " + wire.JSONProblem(err))
	}
	if st.fields == nil {
		return errors.New("a step of the stream is empty")
	}
	st.kind = stringField(st.fields, "type")
	st.signature.WriteString(stringField(st.fields, signatureField))
	if content, ok := st.fields["content"]; ok && st.kind == modelOutputStep {
		if err := json.Unmarshal(content, &st.parts); err != nil {
			return errors.New("the content of a step can't be read: " + wire.JSONProblem(err))
		}
	}
	if summary, ok := st.fields["summary"]; ok && st.kind == thoughtStep {
		if err := json.Unmarshal(summary, &st.summary); err != nil {
			return errors.New("the summary of a step can't be read: " + wire.JSONProblem(err))
		}
	}
	if s.steps == nil {
		s.steps = map[int]*step{}
	}
	s.steps[index] = st
	s.order = append(s.order, index)
	s.received += int64(len(raw))
	if onText != nil {
		onText(domain.TextDelta{Begun: true})
		if st.kind != modelOutputStep {
			onText(domain.TextDelta{Apart: true})
		}
	}
	for _, part := range st.parts {
		s.forward(stringField(part, "text"), onText)
	}
	return nil
}

func (s *answer) extend(index int, d stepDelta, onText domain.OnText) error {
	st := s.steps[index]
	if st == nil {
		return fmt.Errorf("the stream adds to its step %d before it starts", index)
	}
	s.received += int64(len(d.Text) + len(d.Arguments) + len(d.Signature))
	switch d.Type {
	case "text":
		st.text.WriteString(d.Text)
		s.forward(d.Text, onText)
	case "arguments_delta":
		st.arguments.WriteString(d.Arguments)
	case "thought_signature":
		st.signature.WriteString(d.Signature)
	case "thought_summary":
		if len(d.Content) > 0 {
			st.summary = append(st.summary, d.Content)
		}
	}
	return nil
}

func (s *answer) forward(text string, onText domain.OnText) {
	if text == "" || onText == nil {
		return
	}
	s.forwarded = true
	onText(domain.TextDelta{Text: text})
}

func (s *answer) spent(body []byte, now time.Time) domain.Usage {
	if s.usage != nil && s.status != "" {
		return priced(s.model, s.usage.tokens(), now)
	}
	u := domain.Usage{InputTokens: quarter(int64(len(body)))}
	if s.usage != nil && s.usage.Input > 0 {
		u = s.usage.tokens()
	}
	u.OutputTokens = max(u.OutputTokens, quarter(s.received))
	u.Estimated = true
	return priced(s.model, u, now)
}

func quarter(bytes int64) int64 {
	return (bytes + 3) / 4
}

func (st *step) encoded() (jsontext.Value, error) {
	var err error
	set := func(name string, value any) {
		if err == nil {
			st.fields[name], err = json.Marshal(value, json.Deterministic(true))
		}
	}
	if text := st.text.String(); text != "" {
		last := len(st.parts) - 1
		if last < 0 || stringField(st.parts[last], "type") != "text" {
			st.parts = append(st.parts, map[string]jsontext.Value{"type": jsontext.Value(`"text"`)})
			last++
		}
		var whole jsontext.Value
		if whole, err = json.Marshal(stringField(st.parts[last], "text") + text); err != nil {
			return nil, err
		}
		st.parts[last]["text"] = whole
		st.text.Reset()
	}
	if len(st.parts) > 0 {
		set("content", st.parts)
	}
	if len(st.summary) > 0 {
		set("summary", st.summary)
	}
	if signature := st.signature.String(); signature != "" {
		set(signatureField, signature)
	} else {
		delete(st.fields, signatureField)
	}
	if err != nil {
		return nil, err
	}
	return encodeStep(st.fields)
}

func (st *step) call() (domain.ToolCall, error) {
	if args := strings.TrimSpace(st.arguments.String()); args != "" {
		st.fields["arguments"] = jsontext.Value(args)
	}
	args := st.fields["arguments"]
	if len(args) == 0 {
		args = jsontext.Value("{}")
		st.fields["arguments"] = args
	}
	call := domain.ToolCall{ID: stringField(st.fields, "id"), Name: stringField(st.fields, "name"), Input: args}
	if call.ID == "" || call.Name == "" || args.Kind() != '{' || !args.IsValid() {
		return domain.ToolCall{}, errBrokenCall
	}
	return call, nil
}

func (s *answer) message(withCalls bool) (domain.Message, error) {
	msg := domain.Message{Role: domain.RoleAssistant}
	for _, index := range s.order {
		st := s.steps[index]
		block := domain.Block{Kind: domain.BlockOpaque}
		if st.kind == functionCallStep {
			if !withCalls {
				continue
			}
			call, err := st.call()
			if err != nil {
				return domain.Message{}, err
			}
			block.Kind, block.ToolCall = domain.BlockToolCall, call
		}
		raw, err := st.encoded()
		if err != nil {
			return domain.Message{}, fmt.Errorf("encoding a step of the answer: %w", err)
		}
		if st.kind == modelOutputStep {
			if len(st.parts) == 0 {
				continue
			}
			var text strings.Builder
			for _, part := range st.parts {
				text.WriteString(stringField(part, "text"))
			}
			if text.Len() > 0 {
				block.Kind, block.Text = domain.BlockText, text.String()
			}
		}
		block.Provider = domain.ProviderData{Provider: Name, Raw: raw}
		msg.Blocks = append(msg.Blocks, block)
	}
	return msg, nil
}

func (s *answer) stop(msg domain.Message) domain.StopReason {
	if s.failure != nil {
		return domain.StopReason{Kind: domain.StopRefused, Raw: s.failure.code, Detail: s.failure.message}
	}
	stop := domain.StopReason{Kind: domain.StopUnexpected, Raw: s.status, Detail: "the response has this status"}
	switch s.status {
	case statusCompleted, statusRequiresAction:
		stop.Kind, stop.Detail = domain.StopFinished, ""
		if len(msg.ToolCalls()) > 0 {
			stop.Kind = domain.StopToolUse
		}
	case statusIncomplete, statusOverBudget:
		stop.Kind, stop.Detail = domain.StopOutputLimit, ""
	}
	return stop
}

func (s *answer) callsCount() bool {
	return s.failure == nil && slices.Contains([]string{statusCompleted, statusRequiresAction}, s.status)
}

func saysNothing(msg domain.Message) bool {
	return len(msg.ToolCalls()) == 0 && wire.SaysNothing(msg.Text())
}
