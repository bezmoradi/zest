package main

import (
	"context"
	"errors"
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
	stoppingNotice      = "stopping running commands and removing their containers..."
	stoppingNoticeAfter = time.Second
)

type killSwitch struct {
	mu      sync.Mutex
	kills   []*killEntry
	force   func()
	pending []chan struct{}
	failed  []error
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

type killEntry struct {
	kill func() error
}

func (k *killSwitch) add(kill func() error) func() {
	entry := &killEntry{kill: kill}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.kills = append(k.kills, entry)
	return func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.kills = slices.DeleteFunc(k.kills, func(e *killEntry) bool { return e == entry })
	}
}

func (k *killSwitch) fire() {
	k.mu.Lock()
	kills := slices.Clone(k.kills)
	done := make(chan struct{})
	k.pending = append(k.pending, done)
	k.mu.Unlock()
	go func() {
		defer close(done)
		for _, entry := range kills {
			if err := entry.kill(); err != nil {
				k.mu.Lock()
				k.failed = append(k.failed, err)
				k.mu.Unlock()
			}
		}
	}()
}

func (k *killSwitch) wait(w io.Writer) error {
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
	var err error
	select {
	case <-all:
	case <-time.After(stoppingNoticeAfter):
		err = printNotice(w, stoppingNotice)
		<-all
	}
	k.mu.Lock()
	failed := slices.Clone(k.failed)
	k.mu.Unlock()
	for _, f := range failed {
		err = errors.Join(err, f, printNotice(w, "couldn't stop everything: "+newSanitizer().Sanitize(f.Error())))
	}
	return err
}

func exitWith(code int, stderr io.Writer, text string) int {
	if err := printNotice(stderr, text); err != nil && code == agentdomain.ExitSuccess {
		return agentdomain.ExitError
	}
	return code
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) (code int) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	brokenPipes := make(chan os.Signal, 1)
	signal.Notify(brokenPipes, syscall.SIGPIPE)
	defer signal.Stop(brokenPipes)
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	kills := &killSwitch{}
	defer func() {
		if err := kills.wait(stderr); err != nil && code == agentdomain.ExitSuccess {
			code = agentdomain.ExitError
		}
	}()
	go func() {
		received := 0
		for range signals {
			received++
			if received > 1 {
				kills.fire()
				if kills.forceQuit() {
					continue
				}
				interrupted := agentdomain.ExitInterrupted
				if err := kills.wait(stderr); err == nil {
					interrupted = exitWith(interrupted, stderr, "interrupted")
				}
				os.Exit(interrupted)
			}
			cancel()
		}
	}()

	exitCode := agentdomain.ExitSuccess
	root, err := newRootCommand(stdin, stdout, stderr, &exitCode, kills)
	if err != nil {
		return exitWith(agentdomain.ExitError, stderr, err.Error())
	}
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		failed := exitCode
		if failed == agentdomain.ExitSuccess {
			failed = agentdomain.ExitUsage
		}
		return exitWith(failed, stderr, newSanitizer().Reveal(err.Error()))
	}
	return exitCode
}
