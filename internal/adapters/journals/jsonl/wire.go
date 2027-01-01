package jsonl

type wireHeader struct {
	SchemaVersion int        `json:"schema_version"`
	Type          string     `json:"type"`
	SessionID     string     `json:"session_id"`
	Created       string     `json:"created"`
	Root          string     `json:"root"`
	Model         string     `json:"model"`
	Provider      string     `json:"provider"`
	ShellPath     string     `json:"shell_path"`
	ShellVersion  string     `json:"shell_version"`
	ShellRunner   string     `json:"shell_runner"`
	ZestVersion   string     `json:"zest_version"`
	System        string     `json:"system"`
	Tools         []wireTool `json:"tools"`
	WebAccess     *bool      `json:"web_access,omitzero"`
	ForkedFrom    string     `json:"forked_from,omitzero"`
	ForkedAtSeq   int64      `json:"forked_at_seq,omitzero"`
}

type wireTool struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	InputSchema string           `json:"input_schema"`
	Native      string           `json:"native,omitzero"`
	Runs        string           `json:"runs,omitzero"`
	Servers     []wireToolServer `json:"servers,omitempty"`
}

type wireToolServer struct {
	Name  string `json:"name"`
	Tools string `json:"tools"`
}

type wireEnvelope struct {
	SchemaVersion int    `json:"schema_version"`
	Type          string `json:"type"`
}

type wireEntry struct {
	Seq         int64            `json:"seq"`
	ID          string           `json:"id"`
	ParentID    string           `json:"parent_id"`
	Time        string           `json:"time"`
	Type        string           `json:"type"`
	RunID       string           `json:"run_id,omitzero"`
	Trigger     string           `json:"trigger,omitzero"`
	Allow       *[]wireAllow     `json:"allow,omitzero"`
	Added       *wireAllow       `json:"added,omitzero"`
	MCPTools    []string         `json:"allow_mcp_tools,omitzero"`
	AddedMCP    string           `json:"added_mcp_tool,omitzero"`
	ExtTools    []string         `json:"allow_extension_tools,omitzero"`
	AskKinds    []string         `json:"autopilot_asks,omitzero"`
	AddedExt    string           `json:"added_extension_tool,omitzero"`
	Text        *string          `json:"text,omitzero"`
	Typed       string           `json:"typed,omitzero"`
	AllByUser   bool             `json:"all_by_user,omitzero"`
	ByUser      []string         `json:"by_user,omitzero"`
	Note        string           `json:"note,omitzero"`
	FromZest    bool             `json:"from_zest,omitzero"`
	ShellEnded  bool             `json:"shell_ended,omitzero"`
	Effort      string           `json:"effort,omitzero"`
	Images      []wireImage      `json:"images,omitzero"`
	Blocks      []wireBlock      `json:"blocks,omitzero"`
	Stop        *wireStop        `json:"stop,omitzero"`
	Usage       *wireUsage       `json:"usage,omitzero"`
	Disposition string           `json:"disposition,omitzero"`
	LeftOut     int              `json:"left_out,omitzero"`
	StillSent   bool             `json:"still_sent,omitzero"`
	Web         []wireWeb        `json:"web,omitzero"`
	CallID      string           `json:"call_id,omitzero"`
	ParentCall  string           `json:"parent_call_id,omitzero"`
	Agent       string           `json:"agent,omitzero"`
	Tool        string           `json:"tool,omitzero"`
	Action      *wireAction      `json:"action,omitzero"`
	Allowed     *bool            `json:"allowed,omitzero"`
	Source      string           `json:"source,omitzero"`
	Detail      string           `json:"detail,omitzero"`
	PGID        int              `json:"pgid,omitzero"`
	StartTime   string           `json:"start_time,omitzero"`
	Before      *string          `json:"before_sha256,omitzero"`
	After       string           `json:"after_sha256,omitzero"`
	Autopilot   *bool            `json:"autopilot,omitzero"`
	State       string           `json:"state,omitzero"`
	Pending     *bool            `json:"pending,omitzero"`
	Identity    string           `json:"identity,omitzero"`
	DecidedBy   string           `json:"decided_by,omitzero"`
	Choice      string           `json:"choice,omitzero"`
	Result      *wireResult      `json:"result,omitzero"`
	Reason      string           `json:"reason,omitzero"`
	Limit       string           `json:"limit,omitzero"`
	ExitCode    *int             `json:"exit_code,omitzero"`
	Message     string           `json:"message,omitzero"`
	RequestID   string           `json:"request_id,omitzero"`
	ErrorKind   string           `json:"error_kind,omitzero"`
	Status      int              `json:"status,omitzero"`
	Config      []wireSetting    `json:"config,omitzero"`
	Model       string           `json:"model,omitzero"`
	ReadOnly    *bool            `json:"read_only,omitzero"`
	Builder     *bool            `json:"builder,omitzero"`
	Date        string           `json:"date,omitzero"`
	Mode        string           `json:"mode,omitzero"`
	WebAccess   *bool            `json:"web_access,omitzero"`
	System      string           `json:"system,omitzero"`
	Tools       []wireTool       `json:"tools,omitzero"`
	ToolsGone   []string         `json:"tools_removed,omitzero"`
	SkillsHash  string           `json:"skills_hash,omitzero"`
	FilesHash   string           `json:"instructions_hash,omitzero"`
	Hook        *wireHook        `json:"hook,omitzero"`
	Extension   *wireExtension   `json:"extension,omitzero"`
	Door        *wireDoor        `json:"door,omitzero"`
	HookStart   *wireHookStart   `json:"started,omitzero"`
	Outcome     string           `json:"outcome,omitzero"`
	Path        string           `json:"path,omitzero"`
	Focus       string           `json:"focus,omitzero"`
	Name        string           `json:"name,omitzero"`
	Task        string           `json:"task,omitzero"`
	Command     string           `json:"command,omitzero"`
	Snapshot    string           `json:"snapshot,omitzero"`
	NothingRan  bool             `json:"nothing_ran,omitzero"`
	Continues   string           `json:"continues,omitzero"`
	Delivers    string           `json:"delivers,omitzero"`
	Corrections []wireCorrection `json:"corrections,omitzero"`
	Changed     []string         `json:"changed,omitzero"`
	Repository  string           `json:"repository,omitzero"`
	Began       string           `json:"began,omitzero"`
	Undone      string           `json:"undone_id,omitzero"`
	Restored    []string         `json:"restored,omitzero"`
	Removed     []string         `json:"removed,omitzero"`
	BroughtBack []string         `json:"brought_back,omitzero"`
	Left        []string         `json:"left,omitzero"`
	Failed      []string         `json:"failed,omitzero"`
	Unchecked   []string         `json:"unchecked,omitzero"`
	NotCovered  []string         `json:"not_covered,omitzero"`
}

type wireAllow struct {
	Words  []string `json:"words"`
	Prefix bool     `json:"prefix,omitzero"`
}

type wireBlock struct {
	Kind        string `json:"kind"`
	Text        string `json:"text,omitzero"`
	CallID      string `json:"call_id,omitzero"`
	Name        string `json:"name,omitzero"`
	Input       string `json:"input,omitzero"`
	InputBase64 []byte `json:"input_base64,omitzero"`
	CallResult  string `json:"result_content,omitzero"`
	IsError     bool   `json:"is_error,omitzero"`
	Provider    string `json:"provider,omitzero"`
	Model       string `json:"model,omitzero"`
	Raw         string `json:"raw,omitzero"`
	RawBase64   []byte `json:"raw_base64,omitzero"`
}

type wireImage struct {
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	Number    int    `json:"number,omitzero"`
	Path      string `json:"path,omitzero"`
	SourceSum string `json:"source_sha256,omitzero"`
	Data      []byte `json:"data"`
}

type wireWeb struct {
	ID           string `json:"id,omitzero"`
	Kind         string `json:"kind"`
	Query        string `json:"query,omitzero"`
	URL          string `json:"url,omitzero"`
	Error        string `json:"error,omitzero"`
	CostMicroUSD int64  `json:"cost_micro_usd,omitzero"`
}

type wireStop struct {
	Kind   string `json:"kind"`
	Raw    string `json:"raw,omitzero"`
	Detail string `json:"detail,omitzero"`
}

type wireUsage struct {
	InputTokens        int64 `json:"input_tokens,omitzero"`
	OutputTokens       int64 `json:"output_tokens,omitzero"`
	CacheReadTokens    int64 `json:"cache_read_tokens,omitzero"`
	CacheWrite5mTokens int64 `json:"cache_write_5m_tokens,omitzero"`
	CacheWrite1hTokens int64 `json:"cache_write_1h_tokens,omitzero"`
	CostMicroUSD       int64 `json:"cost_micro_usd,omitzero"`
	PriceAssumed       bool  `json:"price_assumed,omitzero"`
	CostUnknown        bool  `json:"cost_unknown,omitzero"`
	Estimated          bool  `json:"estimated,omitzero"`
	Compactions        int64 `json:"compactions,omitzero"`
	ContextTokens      int64 `json:"context_tokens,omitzero"`

	CompactionInputTokens      int64 `json:"compaction_input_tokens,omitzero"`
	CompactionOutputTokens     int64 `json:"compaction_output_tokens,omitzero"`
	CompactionCacheReadTokens  int64 `json:"compaction_cache_read_tokens,omitzero"`
	CompactionCacheWriteTokens int64 `json:"compaction_cache_write_tokens,omitzero"`
}

type wireAction struct {
	Kind        string        `json:"kind"`
	Command     string        `json:"command,omitzero"`
	Path        string        `json:"path,omitzero"`
	Location    string        `json:"location,omitzero"`
	Pattern     string        `json:"pattern,omitzero"`
	Question    string        `json:"question,omitzero"`
	Choices     *[]wireChoice `json:"choices,omitzero"`
	Tasks       *[]wireTask   `json:"tasks,omitzero"`
	Fresh       bool          `json:"fresh,omitzero"`
	Helper      string        `json:"helper,omitzero"`
	Background  bool          `json:"background,omitzero"`
	Operation   string        `json:"operation,omitzero"`
	ShellID     string        `json:"id,omitzero"`
	WaitSeconds int           `json:"wait_seconds,omitzero"`
	Create      bool          `json:"create,omitzero"`
	OldText     *string       `json:"old_text,omitzero"`
	NewText     *string       `json:"new_text,omitzero"`
	Skill       string        `json:"skill,omitzero"`
	File        string        `json:"file,omitzero"`
	Server      string        `json:"server,omitzero"`
	Name        string        `json:"name,omitzero"`
	Args        string        `json:"arguments,omitzero"`
	Offset      int           `json:"offset,omitzero"`
	Limit       int           `json:"limit,omitzero"`
}

type wireChoice struct {
	Text   string `json:"text"`
	Detail string `json:"detail,omitzero"`
}

type wireTask struct {
	ID       string `json:"id"`
	Task     string `json:"task"`
	DoneWhen string `json:"done_when"`
}

type wireResult struct {
	Status       string      `json:"status"`
	NotRunReason string      `json:"not_run_reason,omitzero"`
	ExitCode     *int        `json:"exit_code,omitzero"`
	Truncated    bool        `json:"truncated"`
	Content      string      `json:"content"`
	IsError      bool        `json:"is_error"`
	Images       []wireImage `json:"images,omitzero"`
	Instructions *wireSent   `json:"instructions,omitzero"`
	Report       *wireReport `json:"report,omitzero"`
	Started      bool        `json:"started,omitzero"`
}

type wireCorrection struct {
	Text string `json:"text"`
	Read bool   `json:"read"`
}

type wireReport struct {
	Outcome          string             `json:"outcome"`
	Received         bool               `json:"received"`
	SentBack         bool               `json:"sent_back"`
	Unchanged        bool               `json:"unchanged,omitzero"`
	ChangedCount     int                `json:"changed_count,omitzero"`
	ChangedFiles     []wireChangedFile  `json:"changed_files,omitzero"`
	EditedOutside    []string           `json:"edited_outside,omitzero"`
	CallsAfterReport int                `json:"calls_after_report,omitzero"`
	Tasks            []wireReportedTask `json:"tasks"`
	Missing          []string           `json:"missing"`
	Unknown          []string           `json:"unknown"`
	Repeated         []string           `json:"repeated"`
	NoEvidence       []string           `json:"no_evidence"`
	Decisions        []string           `json:"decisions"`
	Found            []string           `json:"found"`
	OutsideChanges   []string           `json:"outside_changes"`
}

type wireChangedFile struct {
	Path   string `json:"path"`
	Change string `json:"change"`
}

type wireReportedTask struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
}

type wireSent struct {
	Folders []string          `json:"folders"`
	Files   []wireInstruction `json:"files,omitzero"`
	Text    string            `json:"text,omitzero"`
}

type wireInstruction struct {
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

type wireSetting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type wireHookStart struct {
	Event   string   `json:"event"`
	Command []string `json:"command"`
}

type wireHook struct {
	Event     string   `json:"event"`
	Command   []string `json:"command"`
	Status    string   `json:"status"`
	ExitCode  *int     `json:"exit_code,omitzero"`
	Truncated bool     `json:"truncated"`
	Output    string   `json:"output,omitzero"`
}
