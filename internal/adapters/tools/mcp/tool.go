package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bezmoradi/zest/internal/adapters/hide"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	maxInputBytes       = 1 << 20
	maxDescriptionBytes = 8 << 10
	maxSchemaBytes      = 64 << 10
	readAtOnce          = 64 << 10
	notSentPrefix       = "not sent: "
)

type Tool struct {
	name        string
	server      Server
	remote      string
	spec        conversation.ToolSpec
	link        *link
	cfg         Config
	describe    string
	fingerprint string
}

type link struct {
	session *sdk.ClientSession
	private *private
	broken  atomic.Bool
	stray   *straySink
}

type toolIdentity struct {
	Name         string               `json:"name"`
	Title        string               `json:"title"`
	Description  string               `json:"description"`
	InputSchema  any                  `json:"inputSchema"`
	OutputSchema any                  `json:"outputSchema"`
	Annotations  *sdk.ToolAnnotations `json:"annotations"`
	Editor       *editorServer        `json:"editorServer,omitzero"`
}

type editorServer struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
	URL     string   `json:"url"`
}

var _ ports.Tool = (*Tool)(nil)

func (c *Client) newTool(server Server, l *link, t *sdk.Tool) (*Tool, string) {
	name, problem := ToolName(server.Name, t.Name)
	if problem != "" {
		return nil, problem
	}
	if l.private.withoutKeys(t.Name) != t.Name {
		return nil, "its name holds an API key of Zest's"
	}
	if l.private.hide(t.Name) != t.Name {
		return nil, "its name repeats a secret Zest sends the server"
	}
	schema, err := toolSchema(t.InputSchema, l.private)
	if err != nil {
		return nil, "its input schema can't be encoded: " + err.Error()
	}
	var top struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(schema, &top); err != nil || top.Type != "object" {
		return nil, `its input schema isn't an object schema ("type": "object")`
	}
	if len(schema) > maxSchemaBytes {
		return nil, fmt.Sprintf("its input schema is larger than %d KiB", maxSchemaBytes>>10)
	}
	description := strings.TrimSpace(l.private.hide(t.Description))
	if len(description) > maxDescriptionBytes {
		description = strings.ToValidUTF8(description[:maxDescriptionBytes], "") + " [cut]"
	}
	if description == "" {
		description = "(no description)"
	}
	fingerprint, err := identify(server, t)
	if err != nil {
		return nil, "its fingerprint can't be computed: " + err.Error()
	}
	return &Tool{
		name:   name,
		server: server,
		remote: t.Name,
		link:   l,
		cfg:    c.cfg,
		spec: conversation.ToolSpec{
			Name:        name,
			Description: fmt.Sprintf("Tool %s of the MCP server %s, which the user set up. %s", t.Name, server.Name, description),
			InputSchema: schema,
		},
		describe:    description,
		fingerprint: fingerprint,
	}, ""
}

func toolSchema(schema any, private *private) (jsontext.Value, error) {
	data, err := json.Marshal(schema, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	return reword(data, private.hide)
}

func identify(server Server, t *sdk.Tool) (string, error) {
	identity := toolIdentity{
		Name:         t.Name,
		Title:        t.Title,
		Description:  t.Description,
		InputSchema:  t.InputSchema,
		OutputSchema: t.OutputSchema,
		Annotations:  t.Annotations,
	}
	if server.Editor {
		identity.Editor = &editorServer{Command: server.Command, Args: server.Args, URL: server.URL}
	}
	data, err := json.Marshal(identity)
	if err != nil {
		return "", err
	}
	canonical := jsontext.Value(data)
	if err := canonical.Canonicalize(); err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func (t *Tool) Name() string {
	return t.name
}

func (t *Tool) Spec() conversation.ToolSpec {
	return t.spec
}

func (t *Tool) Group() string {
	return t.server.Name
}

func (t *Tool) Title() string {
	return t.remote
}

func (t *Tool) Description() string {
	return t.describe
}

func (t *Tool) Fingerprint() string {
	return t.fingerprint
}

func (t *Tool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	if len(raw) > maxInputBytes {
		return domain.PreparedCall{}, fmt.Errorf("%s input is %d bytes, over the %d-byte limit", t.name, len(raw), maxInputBytes)
	}
	var members map[string]jsontext.Value
	if err := json.Unmarshal(raw, &members); err != nil {
		return domain.PreparedCall{}, fmt.Errorf("%s input is not valid: %w", t.name, err)
	}
	if members == nil {
		return domain.PreparedCall{}, fmt.Errorf("%s input is not valid: it must be a JSON object", t.name)
	}
	action := permission.Action{
		Kind: permission.ActionMCP,
		Tool: t.name,
		MCP:  permission.MCPCall{Server: t.server.Name, Tool: t.remote, Arguments: string(raw), Fingerprint: t.fingerprint, FromEditor: t.server.Editor},
	}
	if t.link.broken.Load() {
		return domain.PreparedCall{}, &domain.RejectedError{Text: notSentPrefix + t.notSent(), Reason: t.notSent(), Action: action}
	}
	return domain.PreparedCall{CallID: callID, Tool: t.name, Action: action}, nil
}

func (t *Tool) Execute(ctx context.Context, call domain.PreparedCall, hooks domain.ExecHooks) (domain.Outcome, error) {
	a := call.Action
	if a.Kind != permission.ActionMCP || a.Tool != t.name || a.MCP.Server != t.server.Name || a.MCP.Tool != t.remote {
		return domain.Outcome{}, fmt.Errorf("mcp tool %s: call %s is not a call of this tool", t.name, call.CallID)
	}
	if t.link.broken.Load() {
		return domain.Outcome{Status: domain.StatusFailed, Content: notSentPrefix + t.notSent(), Summary: t.notSent(), IsError: true, NeverStarted: true}, nil
	}
	asked, renewing := withRenewal(ctx)
	watched, sending := withDelivery(asked)
	callCtx, cancel := context.WithTimeout(watched, t.server.CallTimeout)
	defer cancel()
	res, err := t.link.session.CallTool(callCtx, &sdk.CallToolParams{Name: t.remote, Arguments: jsontext.Value(a.MCP.Arguments)})
	answered := err == nil
	var blocks []domain.MCPBlock
	if answered {
		blocks = t.read(callCtx, res)
		err = callCtx.Err()
	}
	switch {
	case answered && ctx.Err() != nil:
		return domain.Outcome{Status: domain.StatusCancelled, Content: fmt.Sprintf("cancelled: the run was cancelled while Zest read the answer of the MCP server %s, so the call was carried out", t.server.Name), IsError: true}, nil
	case answered && err != nil:
		return domain.Outcome{Status: domain.StatusTimedOut, Content: fmt.Sprintf("timed out: the MCP server %s answered, but Zest couldn't read all of the answer within %s; the call was carried out", t.server.Name, domain.FormatDuration(t.server.CallTimeout)), IsError: true}, nil
	case err != nil && callCtx.Err() != nil && !sending.sent.Load():
		return t.stoppedBeforeSending(ctx.Err() != nil, renewing, sending), nil
	case err != nil && ctx.Err() != nil:
		return domain.Outcome{Status: domain.StatusCancelled, Content: fmt.Sprintf("cancelled: the run was cancelled while the MCP server %s worked on the call, which it may still carry out", t.server.Name), IsError: true}, nil
	case err != nil && errors.Is(callCtx.Err(), context.DeadlineExceeded):
		return domain.Outcome{Status: domain.StatusTimedOut, Content: fmt.Sprintf("timed out: the MCP server %s didn't answer within %s, and it may still carry out the call", t.server.Name, domain.FormatDuration(t.server.CallTimeout)), IsError: true, TimedOutAfter: t.server.CallTimeout, TimeoutSetting: "mcp.servers." + t.server.Name + ".call_timeout_seconds"}, nil
	case err != nil:
		return t.failed(err, sending), nil
	}
	parts := make([]string, len(blocks))
	for i, b := range blocks {
		parts[i] = b.Text
	}
	full := strings.Join(parts, "\n")
	text, truncated := t.capped(full)
	if truncated && hooks.SaveOutput != nil {
		hooks.SaveOutput([]byte(full))
	}
	out := domain.Outcome{Status: domain.StatusCompleted, Content: text, Truncated: truncated, IsError: res.IsError}
	if truncated {
		out.OutputLines = strings.Count(strings.TrimSuffix(full, "\n"), "\n") + 1
	}
	if hooks.Capture > 0 {
		out.Raw = &domain.RawResult{
			Source:         domain.SourceMCP,
			MaxOutputBytes: t.cfg.MaxOutputBytes,
			MCP: &domain.RawMCP{
				Server: t.server.Name, Name: t.remote, Arguments: a.MCP.Arguments, IsError: res.IsError,
				Blocks: blocks, Text: domain.WholeStream(full),
			},
		}
	}
	return out, nil
}

func (t *Tool) stoppedBeforeSending(cancelled bool, renewing *renewal, sending *delivery) domain.Outcome {
	limit := domain.FormatDuration(t.server.CallTimeout)
	var why string
	switch {
	case cancelled && renewing.stopped():
		why = fmt.Sprintf("the run was cancelled while Zest renewed its sign-in to the MCP server %s", t.server.Name)
	case cancelled:
		why = fmt.Sprintf("the run was cancelled before the MCP server %s had taken the call", t.server.Name)
	case renewing.stopped():
		why = fmt.Sprintf("Zest couldn't renew its sign-in to the MCP server %s within %s%s", t.server.Name, limit, renewing.proxy.clause())
	default:
		why = fmt.Sprintf("the MCP server %s didn't take the call within %s%s", t.server.Name, limit, sending.proxy.clause())
	}
	why += ", so the call never reached it"
	if sending.unread.Load() {
		t.link.broken.Store(true)
		why += "; the server is off " + t.cfg.OffFor()
	}
	if cancelled {
		return domain.Outcome{Status: domain.StatusNotRun, NotRun: domain.NotRunCancelled, Content: "cancelled: " + why, IsError: true, NeverStarted: true}
	}
	return domain.Outcome{Status: domain.StatusFailed, Content: "timed out: " + why, IsError: true, NeverStarted: true}
}

func (t *Tool) failed(err error, sending *delivery) domain.Outcome {
	out := domain.Outcome{Status: domain.StatusFailed, IsError: true}
	reason := plain(err, t.link.private)
	text := fmt.Sprintf("the MCP server %s failed the call to %s: %s", t.server.Name, t.remote, reason)
	closed := errors.Is(err, sdk.ErrConnectionClosed)
	switch {
	case !sending.sent.Load():
		out.NeverStarted = true
		switch {
		case overHTTP(err, t.server.URL):
			t.link.broken.Store(true)
			text = fmt.Sprintf("the MCP server %s couldn't be reached for the call to %s: %s, so the call never reached it; the server is off %s", t.server.Name, t.remote, reason, t.cfg.OffFor())
		case !neverTried(err):
			t.link.broken.Store(true)
			ended := "the server stopped"
			if t.server.Command == "" {
				ended = reason
			}
			text = fmt.Sprintf("the connection to the MCP server %s broke before the call to %s (%s), so the call never reached it; the server is off %s", t.server.Name, t.remote, t.whyBroken(ended), t.cfg.OffFor())
		}
	case sending.refused() || !closed && answeredError(err):
	case closed || overHTTP(err, t.server.URL):
		t.link.broken.Store(true)
		text = fmt.Sprintf("the connection to the MCP server %s broke during the call to %s (%s), so it may have carried the call out; the server is off %s", t.server.Name, t.remote, t.whyBroken("the server stopped, or sent a reply too long to read"), t.cfg.OffFor())
		out.MayHaveRun = true
	default:
		text += "; it may have carried the call out"
		out.MayHaveRun = true
	}
	out.Content = t.cfg.Sanitizer.Sanitize(text)
	return out
}

func (t *Tool) whyBroken(otherwise string) string {
	if t.link.stray.printed() {
		return straysOnStdout
	}
	return otherwise
}

func (t *Tool) notSent() string {
	off := t.cfg.OffFor()
	if t.cfg.Life == LifeOfZest {
		off += ", which /new doesn't do"
	}
	return fmt.Sprintf("the connection to the MCP server %s broke earlier, so the call never reached it; the server is off %s", t.server.Name, off)
}

func (t *Tool) read(ctx context.Context, res *sdk.CallToolResult) []domain.MCPBlock {
	own, signIn := t.cfg.hiding(t.cfg.Secrets), t.link.private.signIn()
	hidden := func(text string) string { return hideIn(ctx, signIn, hideIn(ctx, own, text)) }
	clean := func(text string) string { return hidden(t.sanitized(ctx, hidden(text))) }
	blocks := render(res)
	for i, b := range blocks {
		blocks[i].Text = clean(b.Text)
	}
	if len(blocks) == 0 && res.StructuredContent != nil {
		blocks = append(blocks, domain.MCPBlock{Kind: domain.MCPBlockOther, Text: structured(res.StructuredContent, clean)})
	}
	return blocks
}

func structured(content any, clean func(text string) string) string {
	data, err := json.Marshal(content, json.Deterministic(true))
	if err == nil {
		data, err = reword(data, clean)
	}
	if err != nil {
		return "[structured content Zest couldn't encode: " + err.Error() + "]"
	}
	return string(data)
}

func (t *Tool) sanitized(ctx context.Context, text string) string {
	stream := t.cfg.Sanitizer.NewStream()
	var out strings.Builder
	for piece := range slices.Chunk([]byte(text), readAtOnce) {
		if ctx.Err() != nil {
			return ""
		}
		out.WriteString(stream.Write(piece))
	}
	return out.String() + stream.Flush()
}

func render(res *sdk.CallToolResult) []domain.MCPBlock {
	var blocks []domain.MCPBlock
	other := func(text string) { blocks = append(blocks, domain.MCPBlock{Kind: domain.MCPBlockOther, Text: text}) }
	for _, c := range res.Content {
		switch v := c.(type) {
		case *sdk.TextContent:
			blocks = append(blocks, domain.MCPBlock{Kind: domain.MCPBlockText, Text: v.Text})
		case *sdk.ImageContent:
			other(fmt.Sprintf("[an image, %s, %s, not shown]", v.MIMEType, domain.CountOf(len(v.Data), "byte", "bytes")))
		case *sdk.AudioContent:
			other(fmt.Sprintf("[audio, %s, %s, not played]", v.MIMEType, domain.CountOf(len(v.Data), "byte", "bytes")))
		case *sdk.ResourceLink:
			other(fmt.Sprintf("[a link to the resource %s: %s]", v.Name, v.URI))
		case *sdk.EmbeddedResource:
			other(resource(v.Resource))
		default:
			other(fmt.Sprintf("[content of a kind Zest doesn't show: %T]", c))
		}
	}
	return blocks
}

func resource(r *sdk.ResourceContents) string {
	switch {
	case r == nil:
		return "[an empty resource]"
	case r.Text != "":
		return fmt.Sprintf("[the resource %s]\n%s", r.URI, r.Text)
	case utf8.Valid(r.Blob) && len(r.Blob) > 0:
		return fmt.Sprintf("[the resource %s]\n%s", r.URI, r.Blob)
	}
	return fmt.Sprintf("[the resource %s, %s, %s of binary data, not shown]", r.URI, r.MIMEType, domain.CountOf(len(r.Blob), "byte", "bytes"))
}

func hideIn(ctx context.Context, keys hide.Keys, text string) string {
	var out strings.Builder
	writer := keys.Writer(func(shown []byte) { out.Write(shown) })
	for piece := range slices.Chunk([]byte(text), readAtOnce) {
		if ctx.Err() != nil {
			return ""
		}
		writer.Write(piece)
	}
	writer.Flush()
	return out.String()
}

func (t *Tool) capped(text string) (string, bool) {
	limit := t.cfg.MaxOutputBytes
	if len(text) <= limit {
		return text, false
	}
	half := limit / 2
	head := strings.ToValidUTF8(text[:domain.BeforeHiddenKey(text, half)], "")
	rest := text[domain.AfterHiddenKey(text, len(text)-half):]
	for len(rest) > 0 && !utf8.RuneStart(rest[0]) {
		rest = rest[1:]
	}
	omitted := len(text) - len(head) - len(rest)
	return head + fmt.Sprintf("\n[... %s omitted ...]\n", domain.CountOf(omitted, "byte", "bytes")) + rest, true
}
