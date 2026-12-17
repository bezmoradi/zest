package domain

type Leftover struct {
	SessionID string
	CallID    string
	Command   string
	Launch    Launch
}

func BackgroundLaunches(sessionID string, entries []Entry) []Leftover {
	commands := map[string]string{}
	var found []Leftover
	for _, e := range entries {
		switch e.Type {
		case RecordToolRequested:
			if e.Action.Kind == ActionCommand && e.Action.Background {
				commands[e.CallID] = e.Action.Command
			}
		case RecordToolLaunched:
			if command, ok := commands[e.CallID]; ok {
				found = append(found, Leftover{SessionID: sessionID, CallID: e.CallID, Command: command, Launch: e.Launch})
			}
		}
	}
	return found
}
