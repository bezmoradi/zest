package bash

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/tools/toolinput"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	executionports "github.com/bezmoradi/zest/internal/core/execution/ports"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	ShellWatchName   = "shell_watch"
	shellWatchSchema = `{"type":"object","properties":{"id":{"type":"string"},"watch":{"type":"boolean"}},"required":["id","watch"],"additionalProperties":false}`
	shellWatchAbout  = "Watches a background shell, started with bash and background true, so you can end your turn while it runs instead of waiting on it with shell_output: when it ends, Zest sends you how it ended, and starts a new turn for it if you were idle. " +
		"While it prints nothing, Zest tells you once after %s and again after each further %s; then check it with shell_output, stop it with shell_stop, or stop watching it here with watch false, which leaves it running. " +
		"Watch a command whose end you need, such as a build, a test run or a CI check; don't watch one that runs until it is stopped, such as a dev server. It runs without asking."
)

type QuietNotices struct {
	First time.Duration
	Every time.Duration
}

type Watcher struct {
	shells   executionports.BackgroundShells
	sanitize func(string) string
	ready    chan struct{}

	mu      sync.Mutex
	quiet   QuietNotices
	watched map[string]chan struct{}
	pending []domain.ShellNews
}

var _ ports.ShellWatch = (*Watcher)(nil)

func NewWatcher(shells executionports.BackgroundShells, sanitize func(string) string, quiet QuietNotices) *Watcher {
	return &Watcher{quiet: quiet, shells: shells, sanitize: sanitize, ready: make(chan struct{}, 1), watched: map[string]chan struct{}{}}
}

func (w *Watcher) NoticeAfter(quiet QuietNotices) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.quiet = quiet
}

func (w *Watcher) notices() QuietNotices {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.quiet
}

func (w *Watcher) Ready() <-chan struct{} {
	return w.ready
}

func (w *Watcher) Take() []domain.ShellNews {
	w.mu.Lock()
	defer w.mu.Unlock()
	taken := w.pending
	w.pending = nil
	return taken
}

func (w *Watcher) Pending() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.pending) > 0
}

func (w *Watcher) Watching() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.watched) > 0
}

func (w *Watcher) watch(id string) (bool, error) {
	done, err := w.shells.Done(id)
	if err != nil {
		return false, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.watched[id]; ok {
		return false, nil
	}
	stop := make(chan struct{})
	w.watched[id] = stop
	go w.follow(id, done, stop)
	return true, nil
}

func (w *Watcher) unwatch(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	stop, ok := w.watched[id]
	if ok {
		close(stop)
		delete(w.watched, id)
	}
	return ok
}

func (w *Watcher) follow(id string, done <-chan struct{}, stop chan struct{}) {
	defer w.drop(id, stop)
	shell, found := w.shell(id)
	quietSince := lastActivity(shell)
	nudges := w.passed(quietSince)
	for found {
		quiet := w.notices()
		due := quietSince.Add(quiet.First + time.Duration(nudges)*quiet.Every)
		timer := time.NewTimer(time.Until(due))
		select {
		case <-stop:
			timer.Stop()
			return
		case <-done:
			timer.Stop()
			w.ended(id)
			return
		case <-timer.C:
		}
		shell, found = w.shell(id)
		if last := lastActivity(shell); last.After(quietSince) {
			quietSince, nudges = last, 0
			continue
		}
		if found && shell.Running {
			w.add(id, w.quietNotice(shell, time.Since(quietSince)))
			nudges = w.passed(quietSince)
		}
	}
}

func (w *Watcher) passed(quietSince time.Time) int {
	silent, quiet := time.Since(quietSince), w.notices()
	if silent < quiet.First {
		return 0
	}
	return 1 + int((silent-quiet.First)/quiet.Every)
}

func (w *Watcher) ended(id string) {
	shell, found := w.shell(id)
	if !found {
		return
	}
	w.add(id, domain.ShellNews{
		ForModel: w.sanitize(fmt.Sprintf("Background shell %s that you watch ended: %s. Its command: %s. Read what it printed with shell_output.", id, shell.End, shell.Command)),
		ForUser:  w.sanitize(fmt.Sprintf("%s ended: %s · %s", id, shell.End, shell.Command)),
		Ended:    true,
	})
}

func (w *Watcher) drop(id string, stop chan struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.watched[id] == stop {
		delete(w.watched, id)
	}
}

func (w *Watcher) quietNotice(shell execution.BackgroundShell, quiet time.Duration) domain.ShellNews {
	forModel := w.sanitize(fmt.Sprintf("Background shell %s that you watch still runs and has printed nothing for %s. Its command: %s. Check it with shell_output, stop it with shell_stop, or stop watching it with shell_watch and watch false, which leaves it running.", shell.ID, domain.FormatElapsed(quiet), shell.Command))
	return domain.ShellNews{ForModel: forModel, ForUser: w.sanitize(fmt.Sprintf("%s still runs and has printed nothing for %s · %s", shell.ID, domain.FormatElapsed(quiet), shell.Command))}
}

func (w *Watcher) add(id string, news domain.ShellNews) {
	w.mu.Lock()
	if _, ok := w.watched[id]; ok {
		w.pending = append(w.pending, news)
	}
	w.mu.Unlock()
	select {
	case w.ready <- struct{}{}:
	default:
	}
}

func (w *Watcher) shell(id string) (execution.BackgroundShell, bool) {
	for _, shell := range w.shells.List() {
		if shell.ID == id {
			return shell, true
		}
	}
	return execution.BackgroundShell{}, false
}

func lastActivity(shell execution.BackgroundShell) time.Time {
	if shell.LastOutput.After(shell.Started) {
		return shell.LastOutput
	}
	return shell.Started
}

type WatchTool struct {
	watcher *Watcher
}

var _ ports.Tool = (*WatchTool)(nil)

func NewShellWatch(watcher *Watcher) *WatchTool {
	return &WatchTool{watcher: watcher}
}

func (t *WatchTool) Name() string {
	return ShellWatchName
}

func (t *WatchTool) Spec() conversation.ToolSpec {
	about := fmt.Sprintf(shellWatchAbout, domain.FormatElapsed(t.watcher.quiet.First), domain.FormatElapsed(t.watcher.quiet.Every))
	return conversation.ToolSpec{Name: ShellWatchName, Description: about, InputSchema: []byte(shellWatchSchema), ReadOnly: true}
}

type watchInput struct {
	ID    *string `json:"id"`
	Watch *bool   `json:"watch"`
}

func (t *WatchTool) Prepare(_ context.Context, callID string, raw []byte) (domain.PreparedCall, error) {
	var in watchInput
	if err := toolinput.Decode(raw, shellInputBytes, &in); err != nil {
		return domain.PreparedCall{}, err
	}
	if in.ID == nil {
		return domain.PreparedCall{}, errors.New(`"id" is missing or null`)
	}
	if in.Watch == nil {
		return domain.PreparedCall{}, errors.New(`"watch" is missing or null`)
	}
	id := *in.ID
	op := permission.ShellUnwatch
	if *in.Watch {
		op = permission.ShellWatch
	}
	action := permission.Action{Kind: permission.ActionShell, Tool: ShellWatchName, Shell: permission.ShellOp{Operation: op, ID: id}}
	if !shellID.MatchString(id) || !t.watcher.shells.Has(id) {
		return domain.PreparedCall{}, noShell(ShellWatchName, id, action, t.watcher.sanitize)
	}
	return domain.PreparedCall{CallID: callID, Tool: ShellWatchName, Action: action}, nil
}

func (t *WatchTool) Execute(_ context.Context, call domain.PreparedCall, _ domain.ExecHooks) (domain.Outcome, error) {
	a := call.Action
	if a.Kind != permission.ActionShell || a.Tool != ShellWatchName {
		return domain.Outcome{}, fmt.Errorf("%s: call %s is not a %s call", ShellWatchName, call.CallID, ShellWatchName)
	}
	id := a.Shell.ID
	if a.Shell.Operation == permission.ShellUnwatch {
		if !t.watcher.unwatch(id) {
			return domain.Outcome{Status: domain.StatusCompleted, Content: id + " wasn't watched; it is left as it is.", Summary: id + ", not watched"}, nil
		}
		return domain.Outcome{Status: domain.StatusCompleted, Content: "Stopped watching " + id + ". It keeps running until it ends, you stop it with shell_stop, or the session ends.", Summary: id + ", no longer watched"}, nil
	}
	started, err := t.watcher.watch(id)
	if err != nil {
		return domain.Outcome{Status: domain.StatusFailed, Content: t.watcher.sanitize(ShellWatchName + " failed: " + err.Error()), Summary: t.watcher.sanitize(err.Error()), IsError: true}, nil
	}
	if !started {
		return domain.Outcome{Status: domain.StatusCompleted, Content: id + " is already watched.", Summary: id + ", already watched"}, nil
	}
	return domain.Outcome{Status: domain.StatusCompleted, Content: fmt.Sprintf("Watching %s. You can end your turn: when it ends, Zest tells you how, and starts a new turn for it if you are idle.", id), Summary: id + ", watched"}, nil
}
