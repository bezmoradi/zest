package main

import (
	"context"
	"io"
	"log"
	"regexp"
	"strings"

	"github.com/bezmoradi/zest/internal/core/contracts"
)

const textBeforeKeys = "its text is left out, since Zest hasn't read the keys to hide in it yet"

var quotedText = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

type libraryLog struct {
	ctx    context.Context
	logger contracts.Logger
}

func muteLibraryLog() {
	log.SetOutput(io.Discard)
}

func sendLibraryLogTo(ctx context.Context, logger contracts.Logger) {
	log.SetFlags(0)
	log.SetOutput(libraryLog{ctx: context.WithoutCancel(ctx), logger: logger})
}

func (l libraryLog) Write(line []byte) (int, error) {
	text, hidden := keysRead.hideIn(strings.TrimSpace(string(line)))
	if !hidden {
		text = textBeforeKeys
	}
	l.logger.Warn(l.ctx, "a library reported a problem", "error", quotedText.ReplaceAllLiteralString(text, `"…"`))
	return len(line), nil
}
