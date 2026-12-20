package domain

type PolicyTrigger string

const (
	TriggerResume      PolicyTrigger = "resume"
	TriggerReload      PolicyTrigger = "reload"
	TriggerAlwaysAllow PolicyTrigger = "always_allow"
	TriggerAutopilot   PolicyTrigger = "autopilot"
)

type PolicyChange struct {
	Trigger            PolicyTrigger
	Allowlist          Allowlist
	Added              Entry
	MCPTools           []string
	AddedMCPTool       string
	ExtensionTools     []string
	AddedExtensionTool string
	Autopilot          bool
}
