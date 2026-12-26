package skill

import "github.com/bezmoradi/zest/internal/adapters/hide"

func KeysToHide(secrets func() []string, escapes hide.Escapes) hide.Keys {
	return hide.Keys{Secrets: secrets, Escapes: escapes}
}
