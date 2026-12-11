package domain

func (l Location) Describe() string {
	switch l {
	case LocationInside:
		return "inside the project"
	case LocationProtected:
		return "inside the project, protected path: always asks"
	}
	return "outside the project"
}
