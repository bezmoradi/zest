package main

import (
	"fmt"
	"net/http"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
)

func checkProxyOfEveryRequest() error {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return fmt.Errorf("the default HTTP transport is a %T, so Zest can't check the proxy of its requests", http.DefaultTransport)
	}
	transport.Proxy = configs.Proxy
	transport.OnProxyConnectResponse = wire.CheckProxyAnswer
	return nil
}
