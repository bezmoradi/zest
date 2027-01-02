package domain

type ShortText struct {
	Forms []Form
}

type Form struct {
	Name   string
	Text   string
	Role   Role
	MayCut bool
}
