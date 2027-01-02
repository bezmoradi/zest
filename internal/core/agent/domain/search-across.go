package domain

const (
	SearchMatchLines  = 10
	SearchRereadSteps = 1 << 28
)

func SearchAcrossLimit(characters, patternSize int) int {
	return characters + SearchRereadSteps/max(patternSize, 1)
}
