package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/attachments/clipboard"
	"github.com/bezmoradi/zest/internal/adapters/attachments/files"
	agentservices "github.com/bezmoradi/zest/internal/core/agent/services"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
)

func newAttachments(ctx context.Context, cfg configs.Config) (*agentservices.Attachments, error) {
	wiring, ok := providerWirings[cfg.Provider]
	if !ok {
		return nil, fmt.Errorf("unknown provider %q", cfg.Provider)
	}
	reader := clipboard.New(clipboard.Config{
		GOOS:     runtime.GOOS,
		Env:      execution.ChildEnv(os.Environ(), keyVariables(cfg)...),
		Getenv:   os.Getenv,
		LookPath: exec.LookPath,
	})
	return agentservices.NewAttachments(files.Reader{}, reader, wiring.images(), os.TempDir(), hiddenKeys(ctx, cfg)), nil
}

func printImages(attach *agentservices.Attachments, flagged []string, typed string) ([]conversation.Prepared, error) {
	var found []conversation.Prepared
	for _, path := range flagged {
		p, err := attach.File(path)
		if err != nil {
			return nil, usageError{err.Error()}
		}
		if n := len(found) + 1; strings.Contains(typed, conversation.ImageLabel(n, p.Image.Name, len(p.Image.Data))) {
			p.Image.Number = n
		}
		found = append(found, p)
	}
	if typed != "" {
		written, err := attach.InPrompt(typed)
		if err != nil {
			return nil, usageError{err.Error()}
		}
		found = append(found, written...)
	}
	images := make([]conversation.Image, 0, len(found))
	for _, p := range found {
		images = append(images, p.Image)
	}
	if err := attach.Check(images); err != nil {
		return nil, usageError{err.Error()}
	}
	return found, nil
}
