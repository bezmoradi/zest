package domain

type Draw func(Status) ShortText

type Item struct {
	Name  string
	Forms []string
	Draw  Draw
}
