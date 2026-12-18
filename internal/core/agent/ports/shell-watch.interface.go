package ports

type ShellWatch interface {
	Ready() <-chan struct{}
	Take() []string
	Watching() bool
	Pending() bool
}
