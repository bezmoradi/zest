package wire

import "fmt"

func RefusedRequest(what string, status int, reason string) string {
	return fmt.Sprintf("the %s request failed with status %d: %s", what, status, oneLine(reason))
}
