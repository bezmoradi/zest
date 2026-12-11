package domain

type Outcome struct {
	Latest  Version
	Current Version
	Newer   bool
}
