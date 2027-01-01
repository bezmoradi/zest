package jsonl

const schemaVersion = 1

type header struct {
	SchemaVersion  int    `json:"schema_version"`
	Type           string `json:"type"`
	ParentActionID string `json:"parent_action_id,omitzero"`
}

type buildAction struct {
	Kind  string      `json:"kind"`
	Task  string      `json:"task"`
	Tasks []buildTask `json:"tasks"`
	Fresh bool        `json:"fresh"`
}

type buildTask struct {
	ID       string `json:"id"`
	Task     string `json:"task"`
	DoneWhen string `json:"done_when"`
}

type buildMessageAction struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type buildDiffAction struct {
	Kind string `json:"kind"`
	Path string `json:"path,omitzero"`
}

type sessionRecord struct {
	header
	SessionID    string `json:"session_id"`
	Model        string `json:"model"`
	Provider     string `json:"provider"`
	Root         string `json:"root"`
	ZestVersion  string `json:"zest_version"`
	ShellPath    string `json:"shell_path,omitempty"`
	ShellVersion string `json:"shell_version,omitempty"`
	ReadOnly     bool   `json:"read_only"`
}

type textRecord struct {
	header
	Text string `json:"text"`
}

type action struct {
	Kind       string `json:"kind"`
	Command    string `json:"command"`
	Background bool   `json:"background,omitzero"`
}

type shellAction struct {
	Kind        string `json:"kind"`
	Operation   string `json:"operation"`
	ID          string `json:"id"`
	WaitSeconds int    `json:"wait_seconds,omitzero"`
}

type editAction struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Location string `json:"location"`
	Create   bool   `json:"create"`
	OldText  string `json:"old_text"`
	NewText  string `json:"new_text"`
	Diff     string `json:"diff,omitempty"`
}

type skillAction struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	File string `json:"file,omitempty"`
}

type mcpAction struct {
	Kind      string `json:"kind"`
	Server    string `json:"server"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type readAction struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Location string `json:"location"`
	Offset   int    `json:"offset,omitzero"`
	Limit    int    `json:"limit,omitzero"`
}

type searchAction struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Location string `json:"location"`
	Pattern  string `json:"pattern,omitzero"`
	Name     string `json:"name,omitzero"`
}

type toolboxAction struct {
	Kind      string `json:"kind"`
	Operation string `json:"operation"`
	Query     string `json:"query,omitzero"`
	Server    string `json:"server,omitzero"`
	Name      string `json:"name,omitzero"`
	Page      int    `json:"page,omitzero"`
}

type reportAction struct {
	Kind           string         `json:"kind"`
	Tasks          []reportedTask `json:"tasks"`
	Decisions      []string       `json:"decisions"`
	Found          []string       `json:"found"`
	OutsideChanges []string       `json:"outside_changes"`
}

type reportedTask struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
}

type changedFile struct {
	Path   string `json:"path"`
	Change string `json:"change"`
}

type buildReport struct {
	Outcome          string         `json:"outcome"`
	Received         bool           `json:"received"`
	SentBack         bool           `json:"sent_back"`
	Unchanged        bool           `json:"unchanged,omitzero"`
	ChangedCount     int            `json:"changed_count,omitzero"`
	ChangedFiles     []changedFile  `json:"changed_files,omitzero"`
	EditedOutside    []string       `json:"edited_outside,omitzero"`
	CallsAfterReport int            `json:"calls_after_report,omitzero"`
	Tasks            []reportedTask `json:"tasks"`
	Missing          []string       `json:"missing"`
	Unknown          []string       `json:"unknown"`
	Repeated         []string       `json:"repeated"`
	NoEvidence       []string       `json:"no_evidence"`
	Decisions        []string       `json:"decisions"`
	Found            []string       `json:"found"`
	OutsideChanges   []string       `json:"outside_changes"`
}

type notesAction struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type exploreAction struct {
	Kind      string `json:"kind"`
	Operation string `json:"operation,omitzero"`
	Helper    string `json:"helper,omitzero"`
	Question  string `json:"question,omitzero"`
}

type actionRequestedRecord struct {
	header
	ActionID string `json:"action_id"`
	Tool     string `json:"tool"`
	Action   any    `json:"action"`
}

type decisionRecord struct {
	header
	ActionID string `json:"action_id"`
	Allowed  bool   `json:"allowed"`
	Source   string `json:"source"`
	Detail   string `json:"detail,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type actionResultRecord struct {
	header
	ActionID     string       `json:"action_id"`
	Status       string       `json:"status"`
	NotRunReason string       `json:"not_run_reason,omitempty"`
	ExitCode     *int         `json:"exit_code,omitempty"`
	Truncated    bool         `json:"truncated"`
	Output       string       `json:"output"`
	Report       *buildReport `json:"report,omitempty"`
}

type recoveryRecord struct {
	header
	ActionID     string `json:"action_id"`
	Status       string `json:"status"`
	NotRunReason string `json:"not_run_reason,omitempty"`
	ProcessGroup *int   `json:"process_group,omitempty"`
}

type usageRecord struct {
	header
	InputTokens        int64   `json:"input_tokens"`
	OutputTokens       int64   `json:"output_tokens"`
	CacheReadTokens    int64   `json:"cache_read_tokens"`
	CacheWrite5mTokens int64   `json:"cache_write_5m_tokens"`
	CacheWrite1hTokens int64   `json:"cache_write_1h_tokens"`
	CostUSD            float64 `json:"cost_usd"`
	RunCostUSD         float64 `json:"run_cost_usd"`
	RunCostAtLeast     bool    `json:"run_cost_at_least,omitzero"`
	Estimated          bool    `json:"estimated"`
	PriceAssumed       bool    `json:"price_assumed"`
	CostUnknown        bool    `json:"cost_unknown,omitzero"`
	Compactions        int64   `json:"compactions,omitzero"`
	Purpose            string  `json:"purpose,omitempty"`
}

type webRecord struct {
	header
	Kind    string  `json:"kind"`
	Query   string  `json:"query,omitempty"`
	URL     string  `json:"url,omitempty"`
	Error   string  `json:"error,omitempty"`
	CostUSD float64 `json:"cost_usd"`
}

type runEndRecord struct {
	header
	Reason            string   `json:"reason"`
	Limit             string   `json:"limit,omitempty"`
	ExitCode          int      `json:"exit_code"`
	Message           string   `json:"message,omitempty"`
	CheckFilesChanged []string `json:"check_files_changed,omitempty"`
}

type outputLimitContinueRecord struct {
	header
	Try      int `json:"try"`
	MaxTries int `json:"max_tries"`
}
