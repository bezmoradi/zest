package services

import (
	"fmt"
	"strings"
)

var lineBreaks = strings.NewReplacer("\n", `\u000a`, "\r", `\u000d`)

func Notice(format string, args ...any) string {
	return lineBreaks.Replace(fmt.Sprintf(format, args...))
}
