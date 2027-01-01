package domain

import "github.com/bezmoradi/zest/internal/core/permission/domain/asks"

type PolicyTrigger string

const (
	TriggerResume      PolicyTrigger = "resume"
	TriggerReload      PolicyTrigger = "reload"
	TriggerAlwaysAllow PolicyTrigger = "always_allow"
	TriggerStopAsking  PolicyTrigger = "stop_asking"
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
	AskKinds           asks.Set
}
