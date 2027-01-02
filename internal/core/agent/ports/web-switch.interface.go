package ports

type WebSwitch interface {
	WebOn() bool
	SetWeb(on bool) error
}
