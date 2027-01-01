package domain

import conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"

type VettedTool struct {
	Spec conversation.ToolSpec
	Ran  bool
}

func (l Loaded) VettedTools() map[string]VettedTool {
	told := make(map[string]conversation.ToolSpec, len(l.Header.Tools))
	for _, t := range l.Header.Tools {
		told[t.Name] = t
	}
	vetted := make(map[string]VettedTool, len(told))
	for name, t := range told {
		vetted[name] = VettedTool{Spec: t}
	}
	tell := func(tools []conversation.ToolSpec) {
		for _, t := range tools {
			told[t.Name] = t
			if _, known := vetted[t.Name]; !known {
				vetted[t.Name] = VettedTool{Spec: t}
			}
		}
	}
	asked := map[string]string{}
	for _, e := range l.Entries {
		call := e.ParentCallID + "/" + e.CallID
		switch e.Type {
		case RecordBuilderStarted:
			tell(e.Tools)
		case RecordUserMessage:
			tell(e.ToolChanges.Added)
		case RecordToolRequested:
			asked[call] = e.Tool
		case RecordApprovalResolved:
			if t, ok := told[asked[call]]; ok && e.Approval.Allowed {
				vetted[t.Name] = VettedTool{Spec: t, Ran: true}
			}
		}
	}
	return vetted
}
