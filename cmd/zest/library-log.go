package main

import (
	"context"
	"io"
	"log"
	"regexp"
	"strings"

	"github.com/bezmoradi/zest/configs"
	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/contracts"
)

var quotedText = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

type libraryLog struct {
	ctx    context.Context
	logger contracts.Logger
	cfg    configs.Config
}

func muteLibraryLog() {
	log.SetOutput(io.Discard)
}

func sendLibraryLogTo(ctx context.Context, logger contracts.Logger, cfg configs.Config) {
	log.SetFlags(0)
	log.SetOutput(libraryLog{ctx: context.WithoutCancel(ctx), logger: logger, cfg: cfg})
}

func (l libraryLog) Write(line []byte) (int, error) {
	text := agentdomain.HideKeys(strings.TrimSpace(string(line)), hiddenKeys(l.ctx, l.cfg))
	l.logger.Warn(l.ctx, "a library reported a problem", "error", quotedText.ReplaceAllLiteralString(text, `"…"`))
	return len(line), nil
}
