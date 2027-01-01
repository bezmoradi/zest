package domain

import (
	"crypto/sha256"
	"encoding/hex"
)

const (
	noGuide        = "none"
	guideHashBytes = 16
)

func GuideDue(told, block string, whole bool) string {
	now := guideHash(block)
	switch {
	case now == noGuide && !guideTold(told):
		return ""
	case now == told && !whole:
		return ""
	}
	return now
}

func guideHash(block string) string {
	if block == "" {
		return noGuide
	}
	sum := sha256.Sum256([]byte(block))
	return hex.EncodeToString(sum[:guideHashBytes])
}

func guideTold(told string) bool {
	return told != "" && told != noGuide
}

func InstructionsChanged(told, block string) string {
	switch {
	case block == "":
		return "The user's and the project's instruction files you were sent earlier are gone. Don't follow them any more."
	case guideTold(told):
		return "The user's or the project's instruction files changed. The block at the start of this message replaces the one you were sent earlier; instructions sent with a folder still hold."
	}
	return "There are instruction files now. The block at the start of this message holds them."
}

func SkillsChanged(told, block string) string {
	switch {
	case block == "":
		return "The skills you were sent earlier are gone: there are none now."
	case guideTold(told):
		return "The skills changed. The list at the start of this message replaces the one you were sent earlier."
	}
	return "There are skills now. The list at the start of this message holds them."
}
