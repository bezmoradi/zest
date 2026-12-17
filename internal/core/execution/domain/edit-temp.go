package domain

import (
	"crypto/sha256"
	"encoding/hex"
)

const tempTagBytes = 6

func TempTag(callID string) string {
	sum := sha256.Sum256([]byte(callID))
	return hex.EncodeToString(sum[:tempTagBytes])
}
