package ports

type WebSwitch interface {
	SetWeb(on bool) (reaches bool, err error)
	WebStaysOff() bool
}
