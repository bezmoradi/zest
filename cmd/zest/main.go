package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
)

const (
	stoppingNotice      = "stopping running commands and removing their containers"
	stoppingNoticeAfter = time.Second
	goroutineDumpExit   = 2
	uiStopWait          = 2 * time.Second
	insistedStopWait    = 2 * time.Second
	exitReaderGone      = 128 + int(syscall.SIGPIPE)
	firstStackBytes     = 1 << 20
	dumpPieceBytes      = 4 << 10
)

type killSwitch struct {
	mu      sync.Mutex
	kills   []*killEntry
	force   func()
	forced  <-chan struct{}
	pending []chan struct{}
	failed  []error

	servers    []*serverStop
	leaving    io.Writer
	offering   bool
	offered    bool
	noticeErr  error
	endServers bool
	exiting    bool
}

func (k *killSwitch) onForce(force func(), forced <-chan struct{}) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.force = force
	k.forced = forced
}

func (k *killSwitch) forceQuitAndWait(limit time.Duration) {
	k.mu.Lock()
	forced := k.forced
	k.mu.Unlock()
	if !k.forceQuit() {
		return
	}
	select {
	case <-forced:
	case <-time.After(limit):
	}
}

func (k *killSwitch) forceQuit() bool {
	k.mu.Lock()
	force, forced := k.force, k.forced
	k.mu.Unlock()
	if force == nil || ended(forced) {
		return false
	}
	go func() {
		defer restoreTerminalOnPanic()
		force()
	}()
	return true
}

func ended(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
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
	kills := make([]func() error, 0, len(k.kills))
	for _, entry := range k.kills {
		kills = append(kills, entry.kill)
	}
	k.mu.Unlock()
	k.start(kills)
}

func (k *killSwitch) fireAll() {
	k.fire()
	k.fireServers()
}

func (k *killSwitch) fireAllForGood() {
	k.mu.Lock()
	k.endServers = true
	k.mu.Unlock()
	k.fireAll()
}

func (k *killSwitch) exit() {
	k.mu.Lock()
	k.exiting = true
	k.mu.Unlock()
	k.fireAllForGood()
}

func (k *killSwitch) allStopped(stderr io.Writer) bool {
	return k.wait(stderr) == nil
}

func (k *killSwitch) allStoppedWithin(limit time.Duration, stderr io.Writer) bool {
	stopped := make(chan bool, 1)
	go func() {
		defer restoreTerminalOnPanic()
		stopped <- k.allStopped(stderr)
	}()
	select {
	case all := <-stopped:
		return all
	case <-time.After(limit):
		return true
	}
}

func (k *killSwitch) awaitExit() {
	k.mu.Lock()
	exiting := k.exiting
	k.mu.Unlock()
	if exiting {
		select {}
	}
}

func (k *killSwitch) start(kills []func() error) {
	k.mu.Lock()
	done := make(chan struct{})
	k.pending = append(k.pending, done)
	k.mu.Unlock()
	go func() {
		defer restoreTerminalOnPanic()
		defer close(done)
		errs := make([]error, len(kills))
		var running sync.WaitGroup
		for i, kill := range kills {
			running.Go(func() {
				defer restoreTerminalOnPanic()
				errs[i] = kill()
			})
		}
		running.Wait()
		for _, err := range errs {
			k.noteFailure(err)
		}
	}()
}

func (k *killSwitch) noteFailure(err error) {
	if err == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	known := func(other error) bool { return other.Error() == err.Error() }
	if !slices.ContainsFunc(k.failed, known) {
		k.failed = append(k.failed, err)
	}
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
	err = errors.Join(err, k.noticeErr)
	k.mu.Unlock()
	for _, f := range failed {
		err = errors.Join(err, f, printNotice(w, "couldn't stop everything: "+newSanitizer().Sanitize(f.Error())))
	}
	return err
}

func failWith(code *int, err *error, cause error) {
	if cause == nil {
		return
	}
	*err = errors.Join(*err, cause)
	if *code == agentdomain.ExitSuccess {
		*code = agentdomain.ExitError
	}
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
	muteLibraryLog()
	if err := checkProxyOfEveryRequest(); err != nil {
		return exitWith(agentdomain.ExitError, stderr, err.Error())
	}
	if err := saveTerminal(stdin, stdout); err != nil {
		return exitWith(agentdomain.ExitError, stderr, err.Error())
	}
	signals := make(chan os.Signal, 3)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	defer signal.Stop(signals)
	kills := &killSwitch{}
	defer func() {
		kills.awaitExit()
		if kills.endedServers() {
			code = agentdomain.ExitInterrupted
		}
		if err := kills.wait(stderr); err != nil && code == agentdomain.ExitSuccess {
			code = agentdomain.ExitError
		}
	}()
	go func() {
		defer restoreTerminalOnPanic()
		hurried := &hurriedWriter{w: stderr}
		interrupted := "interrupted"
		received := 0
		forced := false
		for s := range signals {
			if s == syscall.SIGQUIT {
				stacks := allStacks()
				kills.exit()
				cancel()
				quitWithDump(hurried, stacks, kills, signals)
			}
			received++
			if s == os.Interrupt {
				if err := endEchoedKeyLine(stderr, hurried); err != nil {
					exitWith(agentdomain.ExitError, hurried, err.Error())
				}
			}
			if !forced && kills.takeOffer() {
				cancel()
				exitWith(agentdomain.ExitInterrupted, hurried, interrupted)
				interrupted = ""
				kills.fireServers()
				continue
			}
			if received == 1 {
				cancel()
				continue
			}
			if !forced {
				forced = true
				if kills.forceQuit() {
					kills.fireAllForGood()
					continue
				}
				kills.exit()
				if !kills.allStopped(hurried) {
					interrupted = ""
				}
			} else {
				kills.exit()
				if !kills.allStoppedWithin(insistedStopWait, hurried) {
					interrupted = ""
				}
			}
			exitRestored(hurried, agentdomain.ExitInterrupted, interrupted)
		}
	}()

	exitCode := agentdomain.ExitSuccess
	root := newRootCommand(stdin, stdout, stderr, &exitCode, kills)
	if err := completeValues(root); err != nil {
		return exitWith(agentdomain.ExitError, stderr, err.Error())
	}
	help := &failureRecorder{to: stdout}
	root.SetOut(help)
	root.SetArgs(args)
	if cmd, err := root.ExecuteContextC(ctx); err != nil {
		if exitCode != agentdomain.ExitInterrupted && ctx.Err() != nil && errors.Is(err, context.Canceled) {
			interrupted := "interrupted"
			if other := besides(err, wasCanceled); other != nil {
				interrupted += "\n" + newSanitizer().Reveal(other.Error())
			}
			return exitWith(agentdomain.ExitInterrupted, stderr, interrupted)
		}
		if onlyShows(cmd) && readerGone(err) {
			if err = besides(err, readerGone); err == nil {
				return exitReaderGone
			}
		}
		failed := exitCode
		switch {
		case failed != agentdomain.ExitSuccess:
		case failedWrite(err):
			failed = agentdomain.ExitError
		default:
			failed = agentdomain.ExitUsage
		}
		return exitWith(failed, stderr, newSanitizer().Reveal(err.Error()))
	}
	if readerGone(help.err) {
		return exitReaderGone
	}
	if help.err != nil {
		return exitWith(agentdomain.ExitError, stderr, help.err.Error())
	}
	return exitCode
}

func besides(err error, known func(error) bool) error {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		var others []error
		for _, part := range joined.Unwrap() {
			others = append(others, besides(part, known))
		}
		return errors.Join(others...)
	}
	if known(err) {
		return nil
	}
	return err
}

func wasCanceled(err error) bool {
	return errors.Is(err, context.Canceled)
}

func exitRestored(stderr io.Writer, code int, text string) {
	if err := hurriedRestore(); err != nil {
		code = exitWith(code, stderr, err.Error())
	}
	if text != "" {
		code = exitWith(code, stderr, text)
	}
	os.Exit(code)
}

func quitWithDump(stderr io.Writer, stacks string, kills *killSwitch, signals <-chan os.Signal) {
	stopped := make(chan struct{})
	go func() {
		defer restoreTerminalOnPanic()
		defer close(stopped)
		kills.forceQuitAndWait(uiStopWait)
		kills.allStopped(stderr)
	}()
	select {
	case <-stopped:
	case <-signals:
		select {
		case <-stopped:
		case <-time.After(insistedStopWait):
		}
	}
	err := hurriedRestore()
	if werr := writeInPieces(stderr, "SIGQUIT: quit\n\n"+stacks); werr != nil {
		err = errors.Join(err, fmt.Errorf("writing the goroutines: %w", werr))
	}
	if err != nil {
		exitWith(goroutineDumpExit, stderr, err.Error())
	}
	os.Exit(goroutineDumpExit)
}

func allStacks() string {
	for size := firstStackBytes; ; size *= 2 {
		buf := make([]byte, size)
		if n := runtime.Stack(buf, true); n < size {
			return string(buf[:n])
		}
	}
}

func writeInPieces(w io.Writer, text string) error {
	for piece := range slices.Chunk([]byte(text), dumpPieceBytes) {
		if _, err := w.Write(piece); err != nil {
			return err
		}
	}
	return nil
}
