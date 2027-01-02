package domain

const autopilotWithoutUndo = "`/undo` is off, so what autopilot deletes or changes can't come back"

func AutopilotWithoutUndo(autopilot, readOnly, undo bool) string {
	if autopilot && !readOnly && !undo {
		return autopilotWithoutUndo
	}
	return ""
}
