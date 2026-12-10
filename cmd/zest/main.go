package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

type killSwitch struct {
	mu    sync.Mutex
	kills []func()
	force func()
}

func (k *killSwitch) onForce(force func()) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.force = force
}

func (k *killSwitch) forceQuit() bool {
	k.mu.Lock()
	force := k.force
	k.mu.Unlock()
	if force == nil {
		return false
	}
	force()
	return true
}

func (k *killSwitch) add(kill func()) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.kills = append(k.kills, kill)
}

func (k *killSwitch) fire() {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, kill := range k.kills {
		kill()
	}
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	brokenPipes := make(chan os.Signal, 1)
	signal.Notify(brokenPipes, syscall.SIGPIPE)
	defer signal.Stop(brokenPipes)
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	kills := &killSwitch{}
	go func() {
		received := 0
		for range signals {
			received++
			if received > 1 {
				kills.fire()
				if kills.forceQuit() {
					continue
				}
				_, _ = fmt.Fprintln(stderr, "zest: interrupted")
				os.Exit(agentdomain.ExitInterrupted)
			}
			cancel()
		}
	}()

	exitCode := agentdomain.ExitSuccess
	root := newRootCommand(stdin, stdout, stderr, &exitCode, kills)
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		_, _ = fmt.Fprintf(stderr, "zest: %v\n", err)
		if exitCode != agentdomain.ExitSuccess {
			return exitCode
		}
		return agentdomain.ExitUsage
	}
	return exitCode
}
