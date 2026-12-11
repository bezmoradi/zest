package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	stoppingNotice      = "zest: stopping running commands and removing their containers..."
	stoppingNoticeAfter = time.Second
)

type killSwitch struct {
	mu      sync.Mutex
	kills   []func()
	force   func()
	pending []chan struct{}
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
	kills := slices.Clone(k.kills)
	done := make(chan struct{})
	k.pending = append(k.pending, done)
	k.mu.Unlock()
	go func() {
		defer close(done)
		for _, kill := range kills {
			kill()
		}
	}()
}

func (k *killSwitch) wait(w io.Writer) {
	k.mu.Lock()
	pending := slices.Clone(k.pending)
	k.mu.Unlock()
	all := make(chan struct{})
	go func() {
		defer close(all)
		for _, done := range pending {
			<-done
		}
	}()
	select {
	case <-all:
		return
	case <-time.After(stoppingNoticeAfter):
	}
	_, _ = fmt.Fprintln(w, stoppingNotice)
	<-all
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
	defer kills.wait(stderr)
	go func() {
		received := 0
		for range signals {
			received++
			if received > 1 {
				kills.fire()
				if kills.forceQuit() {
					continue
				}
				kills.wait(stderr)
				_, _ = fmt.Fprintln(stderr, "zest: interrupted")
				os.Exit(agentdomain.ExitInterrupted)
			}
			cancel()
		}
	}()

	exitCode := agentdomain.ExitSuccess
	root, err := newRootCommand(stdin, stdout, stderr, &exitCode, kills)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "zest: %v\n", err)
		return agentdomain.ExitError
	}
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		_, _ = fmt.Fprintf(stderr, "zest: %s\n", newSanitizer().Reveal(err.Error()))
		if exitCode != agentdomain.ExitSuccess {
			return exitCode
		}
		return agentdomain.ExitUsage
	}
	return exitCode
}
