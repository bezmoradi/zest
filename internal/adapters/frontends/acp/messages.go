package acp

import (
	"encoding/json/jsontext"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	jsonrpcVersion  = "2.0"
	protocolVersion = 2
	maxVersion      = 65535

	codeParse            = -32700
	codeInvalidRequest   = -32600
	codeMethodNotFound   = -32601
	codeInvalidParams    = -32602
	codeInternal         = -32603
	codeCancelled        = -32800
	codeAuthRequired     = -32000
	codeNotFound         = -32002
	codeVersionMismatch  = -32022
	methodCancelRequest  = "$/cancel_request"
	methodSessionUpdate  = "session/update"
	methodAuthStatusNote = "auth/status_update"
	methodPermission     = "session/request_permission"
	methodElicit         = "elicitation/create"
)

type envelope struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id,omitzero"`
	Method  *string        `json:"method,omitzero"`
	Params  jsontext.Value `json:"params,omitzero"`
	Result  jsontext.Value `json:"result,omitzero"`
	Error   *wireError     `json:"error,omitzero"`
}

type wireError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitzero"`
}

type outResponse struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id"`
	Result  any            `json:"result,omitzero"`
	Error   *wireError     `json:"error,omitzero"`
}

type outRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type outNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type empty struct{}

type implementation struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitzero"`
	Version string `json:"version"`
}

type initializeParams struct {
	Info         *implementation `json:"info"`
	Capabilities struct {
		Auth *struct {
			Terminal *empty `json:"terminal"`
		} `json:"auth"`
		Elicitation *struct {
			Form *empty `json:"form"`
		} `json:"elicitation"`
	} `json:"capabilities"`
}

type initializeResult struct {
	ProtocolVersion int            `json:"protocolVersion"`
	Info            implementation `json:"info"`
	Capabilities    agentCaps      `json:"capabilities"`
	AuthMethods     []authMethod   `json:"authMethods"`
}

type agentCaps struct {
	Session sessionCaps `json:"session"`
	Auth    authCaps    `json:"auth"`
}

type sessionCaps struct {
	Prompt promptCaps `json:"prompt"`
	MCP    mcpCaps    `json:"mcp"`
	Delete empty      `json:"delete"`
}

type promptCaps struct {
	Image           empty `json:"image"`
	EmbeddedContext empty `json:"embeddedContext"`
}

type mcpCaps struct {
	Stdio empty `json:"stdio"`
	HTTP  empty `json:"http"`
}

type authCaps struct {
	Status empty `json:"status"`
}

type authMethod struct {
	Type        string   `json:"type"`
	MethodID    string   `json:"methodId"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitzero"`
	Args        []string `json:"args,omitzero"`
}

type unsupportedVersion struct {
	Requested int64 `json:"requested"`
	Supported []int `json:"supported"`
}

type loginParams struct {
	MethodID *string `json:"methodId"`
}

type authStatus struct {
	State    string        `json:"state"`
	Accounts []authAccount `json:"accounts,omitzero"`
}

type authAccount struct {
	Label       string `json:"label"`
	Description string `json:"description,omitzero"`
	Active      bool   `json:"active"`
}

type sessionRef struct {
	SessionID *string `json:"sessionId"`
}

type notFound struct {
	SessionID string `json:"sessionId"`
}

type mcpServerParam struct {
	Type    string      `json:"type"`
	Name    string      `json:"name"`
	Command string      `json:"command"`
	Args    []string    `json:"args"`
	Env     []nameValue `json:"env"`
	URL     string      `json:"url"`
	Headers []nameValue `json:"headers"`
}

type nameValue struct {
	Name  *string `json:"name"`
	Value *string `json:"value"`
}

type newParams struct {
	Cwd        *string          `json:"cwd"`
	MCPServers []mcpServerParam `json:"mcpServers"`
}

type replayFrom struct {
	Type *string `json:"type"`
}

type resumeParams struct {
	SessionID  *string          `json:"sessionId"`
	Cwd        *string          `json:"cwd"`
	MCPServers []mcpServerParam `json:"mcpServers"`
	ReplayFrom jsontext.Value   `json:"replayFrom"`
}

type setupResult struct {
	SessionID     string             `json:"sessionId,omitzero"`
	ConfigOptions []configOption     `json:"configOptions"`
	Commands      []availableCommand `json:"availableCommands"`
}

type listParams struct {
	Cwd    *string `json:"cwd"`
	Cursor *string `json:"cursor"`
}

type listResult struct {
	Sessions   []sessionInfo `json:"sessions"`
	NextCursor string        `json:"nextCursor,omitzero"`
}

type sessionInfo struct {
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd"`
	Title     string `json:"title,omitzero"`
	UpdatedAt string `json:"updatedAt,omitzero"`
}

type promptParams struct {
	SessionID      *string          `json:"sessionId"`
	Prompt         []jsontext.Value `json:"prompt"`
	IdempotencyKey jsontext.Value   `json:"idempotencyKey"`
}

type promptResult struct {
	MessageID string `json:"messageId"`
}

type contentBlock struct {
	Type     string            `json:"type"`
	Text     *string           `json:"text,omitzero"`
	Data     *string           `json:"data,omitzero"`
	MimeType *string           `json:"mimeType,omitzero"`
	URI      *string           `json:"uri,omitzero"`
	Name     *string           `json:"name,omitzero"`
	Resource *embeddedResource `json:"resource,omitzero"`
}

type embeddedResource struct {
	URI      *string `json:"uri"`
	MimeType *string `json:"mimeType"`
	Text     *string `json:"text"`
	Blob     *string `json:"blob"`
}

type setConfigParams struct {
	SessionID *string        `json:"sessionId"`
	ConfigID  *string        `json:"configId"`
	Type      *string        `json:"type"`
	Value     jsontext.Value `json:"value"`
}

type configResult struct {
	ConfigOptions []configOption `json:"configOptions"`
}

type configOption struct {
	ConfigID     string         `json:"configId"`
	Name         string         `json:"name"`
	Description  string         `json:"description,omitzero"`
	Category     string         `json:"category"`
	Type         string         `json:"type"`
	CurrentValue string         `json:"currentValue"`
	Options      []configChoice `json:"options"`
}

type configChoice struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitzero"`
}

type availableCommand struct {
	Type        string        `json:"type"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Input       *commandInput `json:"input,omitzero"`
}

type commandInput struct {
	Hint string `json:"hint"`
}

type cancelRequestParams struct {
	RequestID jsontext.Value `json:"requestId"`
}

type outCancelRequest struct {
	RequestID int64 `json:"requestId"`
}

type updateParams struct {
	SessionID string `json:"sessionId"`
	Update    any    `json:"update"`
}

type stateUpdate struct {
	SessionUpdate string     `json:"sessionUpdate"`
	State         string     `json:"state"`
	StopReason    string     `json:"stopReason,omitzero"`
	Error         *wireError `json:"error,omitzero"`
}

type messageUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	MessageID     string `json:"messageId"`
	Content       []any  `json:"content"`
}

type chunkUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	MessageID     string `json:"messageId"`
	Content       any    `json:"content"`
}

type textBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type imageBlock struct {
	Type     string `json:"type"`
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type toolCallUpdate struct {
	SessionUpdate string     `json:"sessionUpdate,omitzero"`
	ToolCallID    string     `json:"toolCallId"`
	Name          string     `json:"name,omitzero"`
	Title         string     `json:"title,omitzero"`
	Kind          string     `json:"kind,omitzero"`
	Status        string     `json:"status,omitzero"`
	Content       []any      `json:"content,omitzero"`
	Locations     []location `json:"locations,omitzero"`
	RawInput      any        `json:"rawInput,omitzero"`
	RawOutput     any        `json:"rawOutput,omitzero"`
	Meta          *toolMeta  `json:"_meta,omitzero"`
}

type toolMeta struct {
	ParentToolCallID string `json:"parentToolCallId"`
}

func parentMeta(parent string) *toolMeta {
	if parent == "" {
		return nil
	}
	return &toolMeta{ParentToolCallID: parent}
}

type location struct {
	Path string `json:"path"`
	Line *int   `json:"line,omitzero"`
}

type toolContent struct {
	Type    string    `json:"type"`
	Content textBlock `json:"content"`
}

type diffContent struct {
	Type    string       `json:"type"`
	Changes []diffChange `json:"changes"`
	Patch   *diffPatch   `json:"patch,omitzero"`
}

type diffChange struct {
	Operation string `json:"operation"`
	Path      string `json:"path"`
}

type diffPatch struct {
	Format string `json:"format"`
	Text   string `json:"text"`
}

type commandOutput struct {
	ExitCode  *int `json:"exitCode,omitzero"`
	Truncated bool `json:"truncated"`
}

type usageUpdate struct {
	SessionUpdate string     `json:"sessionUpdate"`
	Used          *int64     `json:"used,omitzero"`
	Cost          *cost      `json:"cost,omitzero"`
	Meta          *usageMeta `json:"_meta,omitzero"`
}

type usageMeta struct {
	CostUnknown  bool `json:"costUnknown,omitzero"`
	PriceAssumed bool `json:"priceAssumed,omitzero"`
}

func costUpdate(spent conversation.Usage) usageUpdate {
	update := usageUpdate{SessionUpdate: "usage_update"}
	if !spent.CostUnknown {
		update.Cost = &cost{Amount: float64(spent.CostMicroUSD) / microUSD, Currency: "USD"}
	}
	if spent.CostUnknown || spent.PriceAssumed {
		update.Meta = &usageMeta{CostUnknown: spent.CostUnknown, PriceAssumed: spent.PriceAssumed}
	}
	return update
}

type cost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

type noticeUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	Severity      string `json:"severity"`
	Title         string `json:"title"`
	Description   string `json:"description,omitzero"`
}

type infoUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	Title         string `json:"title,omitzero"`
	UpdatedAt     string `json:"updatedAt,omitzero"`
}

type configUpdate struct {
	SessionUpdate string         `json:"sessionUpdate"`
	ConfigOptions []configOption `json:"configOptions"`
}

type compactionUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	CompactionID  string `json:"compactionId"`
	Status        string `json:"status"`
}

type plainUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
}

type permissionParams struct {
	SessionID   string             `json:"sessionId"`
	Title       string             `json:"title"`
	Description string             `json:"description,omitzero"`
	Subject     permissionSubject  `json:"subject"`
	Options     []permissionOption `json:"options"`
}

type permissionSubject struct {
	Type     string         `json:"type"`
	ToolCall toolCallUpdate `json:"toolCall"`
}

type permissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

type permissionResult struct {
	Outcome *struct {
		Outcome  *string `json:"outcome"`
		OptionID *string `json:"optionId"`
	} `json:"outcome"`
}
