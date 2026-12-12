package domain

type PolicyTrigger string

const (
	TriggerResume      PolicyTrigger = "resume"
	TriggerReload      PolicyTrigger = "reload"
	TriggerAlwaysAllow PolicyTrigger = "always_allow"
	TriggerAcceptEdits PolicyTrigger = "accept_edits"
)

type PolicyChange struct {
	Trigger      PolicyTrigger
	Allowlist    Allowlist
	Added        Entry
	MCPTools     []string
	AddedMCPTool string
	AcceptEdits  bool
	Yes          bool
}
