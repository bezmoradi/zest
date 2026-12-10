package domain

type Outcome struct {
	Asked   bool
	Latest  Version
	Current Version
	Newer   bool
}
