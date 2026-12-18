package ports

type EffortSwitch interface {
	Effort() string
	SetEffort(level string) error
}
