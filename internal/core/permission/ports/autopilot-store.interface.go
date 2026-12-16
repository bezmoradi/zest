package ports

type AutopilotStore interface {
	Autopilot() bool
	StoreAutopilot(on bool)
}
