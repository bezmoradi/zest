package mcp

import (
	"context"
	"sync"
	"sync/atomic"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type toolChanges struct {
	server string
	tell   func(server string)
	listed atomic.Bool
	once   sync.Once
}

func (t *toolChanges) options() *sdk.ClientOptions {
	if t.tell == nil {
		return nil
	}
	return &sdk.ClientOptions{ToolListChangedHandler: t.changed}
}

func (t *toolChanges) changed(context.Context, *sdk.ToolListChangedRequest) {
	if t.listed.Load() {
		t.once.Do(func() { t.tell(t.server) })
	}
}
