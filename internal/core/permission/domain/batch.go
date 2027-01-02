package domain

import "strconv"

const BatchChangedNotice = "it changed after you allowed it together with the others, so it asks again on its own"

func BatchDetail(allowed bool, calls int) string {
	if allowed {
		return "allow these " + strconv.Itoa(calls)
	}
	return "deny these " + strconv.Itoa(calls)
}

func (r ApprovalRequest) Batchable() bool {
	if r.MustAsk() || r.Action.Kind == ActionSkill || r.Action.Kind == ActionMCP || r.Action.Kind == ActionExplore || r.Action.Kind == ActionShell || r.Action.Kind == ActionNotes || r.Action.Kind == ActionToolbox || r.Action.Kind == ActionBuild || r.Action.Kind == ActionBuildDiff || r.Action.Kind == ActionBuildReport || r.Action.Kind == ActionBuildMessage || r.Action.Kind == ActionQuestion || r.Action.Background || r.Action.ReadsFiles() {
		return false
	}
	return r.Action.Kind != ActionEdit || r.Action.Edit.Location != LocationProtected
}
