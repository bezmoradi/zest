package acp

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	agentdomain "github.com/bezmoradi/zest/internal/core/agent/domain"
	agentports "github.com/bezmoradi/zest/internal/core/agent/ports"
	"github.com/bezmoradi/zest/internal/core/contracts"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permissionports "github.com/bezmoradi/zest/internal/core/permission/ports"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	methodKey      = "zest-key"
	methodTerminal = "zest-setup"
	setupArgument  = "setup"
	authStateOK    = "authenticated"
	authStateNone  = "unauthenticated"
	maxKeys        = 1024
)

type KeyState struct {
	OldAddress bool
	Plan       string
	Present    bool
	Source     string
	Problem    string
}

type Setup struct {
	Root       string
	MCPServers []MCPServer
	Sink       agentports.EventSink
	Prompter   permissionports.Prompter
	Asker      agentports.Questioner
	TakesForms bool
}

type MCPServer struct {
	Name    string
	Command string
	Args    []string
	Env     []Pair
	URL     string
	Headers []Pair
}

type Pair struct {
	Name  string
	Value string
}

type Session struct {
	Info          agentdomain.SessionInfo
	Skills        agentdomain.Skills
	SkillCommands agentports.SkillCommands
	Extensions    []agentdomain.ActiveExtension
	Runner        agentports.Runner
	Agents        agentdomain.Agents
	Reviewer      agentports.Reviewer
	AgentRunner   agentports.AgentRunner
	Autopilot     permissionports.AutopilotSwitch
	Model         agentports.ModelSwitch
	Effort        agentports.EffortSwitch
	Entries       []session.Entry
	Usage         conversation.Usage
	Notices       []string
	Close         func() error
}

type Host interface {
	Key(ctx context.Context) KeyState
	New(ctx context.Context, setup Setup) (Session, error)
	Resume(ctx context.Context, id string, setup Setup) (Session, error)
	List() ([]session.Summary, error)
	Transcript(id string) (session.Loaded, error)
	Delete(id string) error
}

type Images interface {
	Prepare(name string, data []byte) (conversation.Image, error)
	Check(images []conversation.Image) error
}

type Model struct {
	ID          string
	Name        string
	Description string
}

type Config struct {
	In           io.Reader
	Out          io.Writer
	Host         Host
	Images       Images
	Sanitizer    contracts.Sanitizer
	HiddenKeys   func() []string
	SignIn       string
	Logger       contracts.Logger
	Version      string
	Models       []Model
	EffortLevels func(model string) []string
	Provider     string
	RequestGrace time.Duration
	Closing      func()

	TerminalCommand func(name string) bool
	SettingName     func(name string) bool
	NoLimits        func() bool
	ResumeCommand   func(id string) string
}

type InvalidError struct {
	Err error
}

func (e *InvalidError) Error() string { return e.Err.Error() }

func (e *InvalidError) Unwrap() error { return e.Err }

type Agent struct {
	cfg  Config
	conn *conn
	ctx  context.Context

	initialized  bool
	otherSeen    bool
	terminalAuth bool
	takesForms   bool
	requests     sync.WaitGroup

	mu        sync.Mutex
	stopped   bool
	loggedOut bool
	lastAuth  string
	sessions  map[string]*sess
	keys      map[promptKey]string
	keyOrder  []promptKey
	handlers  map[string]handler
}

type handler func(ctx context.Context, params jsontext.Value) (any, error)

func New(cfg Config) *Agent {
	a := &Agent{cfg: cfg, sessions: map[string]*sess{}, keys: map[promptKey]string{}}
	a.conn = newConn(cfg.Out, func(err error) {
		cfg.Logger.Error(context.Background(), "acp connection", "error", err.Error())
	})
	a.handlers = map[string]handler{
		"auth/login":                a.login,
		"auth/logout":               a.logout,
		"auth/status":               a.status,
		"session/new":               a.newSession,
		"session/resume":            a.resumeSession,
		"session/list":              a.listSessions,
		"session/close":             a.closeSession,
		"session/delete":            a.deleteSession,
		"session/set_config_option": a.setConfigOption,
	}
	return a
}

type readResult struct {
	line    []byte
	tooLong bool
}

func (a *Agent) Serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a.ctx = ctx
	lines := make(chan readResult)
	failed := make(chan error, 1)
	go func() {
		reader := newLineReader(a.cfg.In)
		for {
			line, tooLong, err := reader.next()
			if err != nil {
				failed <- err
				return
			}
			select {
			case lines <- readResult{line: line, tooLong: tooLong}:
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			a.shutdown()
			return nil
		case err := <-failed:
			a.shutdown()
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("reading from the editor: %w", err)
		case r := <-lines:
			a.handle(r)
		}
	}
}

func (a *Agent) shutdown() {
	a.cfg.Closing()
	a.conn.shut()
	a.mu.Lock()
	a.stopped = true
	all := make([]*sess, 0, len(a.sessions))
	for _, s := range a.sessions {
		all = append(all, s)
	}
	a.sessions = map[string]*sess{}
	a.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range all {
		wg.Go(s.close)
	}
	wg.Wait()
	a.awaitRequests()
}

func (a *Agent) awaitRequests() {
	answered := make(chan struct{})
	go func() {
		a.requests.Wait()
		close(answered)
	}()
	timer := time.NewTimer(a.cfg.RequestGrace)
	defer timer.Stop()
	select {
	case <-answered:
	case <-timer.C:
		a.cfg.Logger.Warn(context.Background(), "ended while a request was still stopping", "waited", a.cfg.RequestGrace.String())
	}
}

func (a *Agent) handle(r readResult) {
	if r.tooLong {
		a.conn.fail(nil, newError(codeInvalidRequest, "Invalid request: the message is larger than %d MiB", maxLineBytes>>20))
		return
	}
	if len(bytes.TrimSpace(r.line)) == 0 {
		return
	}
	env, bad := classify(r.line)
	if bad != nil {
		a.conn.fail(env.ID, bad)
		return
	}
	switch {
	case env.Method != nil && env.ID != nil:
		a.request(env)
	case env.Method != nil:
		a.notification(*env.Method, env.Params)
	case env.ID != nil && (env.Result != nil || env.Error != nil):
		a.conn.answered(env)
	case env.ID != nil:
		a.cfg.Logger.Warn(a.ctx, "ignored a response with neither a result nor an error", "id", string(env.ID))
	default:
		a.conn.fail(env.ID, newError(codeInvalidRequest, "Invalid request: the message is neither a request, a notification nor a response"))
	}
}

func (a *Agent) request(env envelope) {
	method := *env.Method
	if env.Params == nil {
		env.Params = jsontext.Value("{}")
	}
	if method == "initialize" {
		if a.otherSeen {
			a.conn.fail(env.ID, newError(codeInvalidRequest, "Invalid request: initialize can't be repeated after another request"))
			return
		}
		result, err := a.initialize(env.Params)
		if err != nil {
			a.conn.fail(env.ID, err)
			return
		}
		a.conn.respond(env.ID, result)
		return
	}
	if !a.initialized {
		a.conn.fail(env.ID, newError(codeInvalidRequest, "Invalid request: send initialize first"))
		return
	}
	a.otherSeen = true
	if method == "session/prompt" {
		a.prompt(env.ID, env.Params)
		return
	}
	h, ok := a.handlers[method]
	if !ok {
		a.conn.fail(env.ID, newError(codeMethodNotFound, "Method not found: %s", method))
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	if !a.conn.track(env.ID, cancel) {
		cancel()
		a.conn.fail(env.ID, duplicateID(env.ID))
		return
	}
	a.requests.Go(func() {
		defer cancel()
		result, err := h(ctx, env.Params)
		a.conn.untrack(env.ID)
		if err != nil {
			a.conn.fail(env.ID, err)
			return
		}
		if first, ok := result.(respondFirst); ok {
			a.conn.respond(env.ID, first.result)
			first.then()
			return
		}
		a.conn.respond(env.ID, result)
	})
}

func (a *Agent) notification(method string, params jsontext.Value) {
	if !a.initialized {
		return
	}
	switch method {
	case methodCancelRequest:
		var p cancelRequestParams
		if json.Unmarshal(params, &p) == nil && p.RequestID != nil && validID(p.RequestID) {
			a.conn.cancelInbound(p.RequestID)
		}
	case "session/cancel":
		var p sessionRef
		if json.Unmarshal(params, &p) == nil && p.SessionID != nil {
			if s := a.active(*p.SessionID); s != nil {
				s.cancel()
			}
		}
	}
}

func (a *Agent) initialize(params jsontext.Value) (any, error) {
	var head struct {
		ProtocolVersion jsontext.Value `json:"protocolVersion"`
	}
	if err := json.Unmarshal(params, &head); err != nil || head.ProtocolVersion == nil {
		return nil, invalidParams("Invalid params: initialize needs protocolVersion, an integer from 0 to %d", maxVersion)
	}
	var version int64
	if err := json.Unmarshal(head.ProtocolVersion, &version); err != nil || version < 0 || version > maxVersion {
		return nil, invalidParams("Invalid params: protocolVersion must be an integer from 0 to %d", maxVersion)
	}
	if version < protocolVersion {
		return nil, &rpcError{code: codeVersionMismatch, message: "Unsupported protocol version: `zest acp` speaks only version 2", data: unsupportedVersion{Requested: version, Supported: []int{protocolVersion}}}
	}
	var p initializeParams
	if err := json.Unmarshal(params, &p); version == protocolVersion && (err != nil || p.Info == nil) {
		return nil, invalidParams("Invalid params: initialize needs info naming the client, and capabilities, if any, as version 2 defines them")
	}
	a.initialized = true
	a.takesForms = p.Capabilities.Elicitation != nil && p.Capabilities.Elicitation.Form != nil
	a.terminalAuth = p.Capabilities.Auth != nil && p.Capabilities.Auth.Terminal != nil
	methods := []authMethod{{
		Type:        "agent",
		MethodID:    methodKey,
		Name:        "Zest's API key",
		Description: "Checks that Zest has " + article(a.cfg.Provider) + " " + a.cfg.Provider + " API key, from its key file (`zest key set`) or its environment variable" + a.cfg.SignIn + ".",
	}}
	if a.terminalAuth {
		methods = append(methods, authMethod{
			Type:        "terminal",
			MethodID:    methodTerminal,
			Name:        "Set up Zest in a terminal",
			Description: "Runs `zest acp setup`, which opens Zest's welcome screen to ask for the provider, its API key or a browser sign-in, and the model.",
			Args:        []string{setupArgument},
		})
	}
	a.mu.Lock()
	a.lastAuth = a.authState(a.ctx).State
	a.mu.Unlock()
	return initializeResult{
		ProtocolVersion: protocolVersion,
		Info:            implementation{Name: "zest", Title: "Zest", Version: a.cfg.Version},
		AuthMethods:     methods,
	}, nil
}

func (a *Agent) authState(ctx context.Context) authStatus {
	key := a.cfg.Host.Key(ctx)
	if !key.Present || a.loggedOut {
		return authStatus{State: authStateNone}
	}
	if key.Plan != "" {
		return authStatus{State: authStateOK, Accounts: []authAccount{{Label: key.Plan, Description: "Zest reads it from " + key.Source, Active: true}}}
	}
	return authStatus{State: authStateOK, Accounts: []authAccount{{Label: a.cfg.Provider + " API key", Description: "Zest reads it from " + key.Source, Active: true}}}
}

func (a *Agent) status(ctx context.Context, _ jsontext.Value) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.authState(ctx), nil
}

func (a *Agent) login(ctx context.Context, params jsontext.Value) (any, error) {
	var p loginParams
	if err := json.Unmarshal(params, &p); err != nil || p.MethodID == nil {
		return nil, invalidParams("Invalid params: auth/login needs methodId")
	}
	if *p.MethodID != methodKey {
		return nil, invalidParams("Invalid params: %q isn't a sign-in method auth/login runs; use %q", *p.MethodID, methodKey)
	}
	key := a.cfg.Host.Key(ctx)
	if !key.Present {
		return nil, authRequired(key)
	}
	a.mu.Lock()
	a.loggedOut = false
	a.mu.Unlock()
	a.reportAuth(ctx)
	return empty{}, nil
}

func (a *Agent) logout(ctx context.Context, _ jsontext.Value) (any, error) {
	a.mu.Lock()
	a.loggedOut = true
	a.mu.Unlock()
	a.reportAuth(ctx)
	return empty{}, nil
}

func (a *Agent) reportAuth(ctx context.Context) {
	a.mu.Lock()
	state := a.authState(ctx)
	changed := state.State != a.lastAuth
	a.lastAuth = state.State
	a.mu.Unlock()
	if changed {
		a.conn.notify(methodAuthStatusNote, state)
	}
}

func authRequired(key KeyState) error {
	if key.OldAddress {
		return newError(codeAuthRequired, "Authentication required: %s", key.Problem)
	}
	return newError(codeAuthRequired, "Authentication required: %s; run `zest acp setup` in a terminal to set one up", key.Problem)
}

func (a *Agent) requireAuth(ctx context.Context) error {
	a.mu.Lock()
	out := a.loggedOut
	a.mu.Unlock()
	if out {
		return newError(codeAuthRequired, "Authentication required: this connection signed out; sign in again with auth/login")
	}
	if key := a.cfg.Host.Key(ctx); !key.Present {
		return authRequired(key)
	}
	return nil
}

func (a *Agent) active(id string) *sess {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sessions[id]
}

func (a *Agent) recallKey(id, key string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	messageID, ok := a.keys[promptKey{session: id, key: key}]
	return messageID, ok
}

func (a *Agent) rememberKey(id, key, messageID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	k := promptKey{session: id, key: key}
	if _, known := a.keys[k]; !known {
		a.keyOrder = append(a.keyOrder, k)
	}
	a.keys[k] = messageID
	if len(a.keyOrder) > maxKeys {
		delete(a.keys, a.keyOrder[0])
		a.keyOrder = slices.Delete(a.keyOrder, 0, 1)
	}
}

func (a *Agent) forgetKeys(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.keyOrder = slices.DeleteFunc(a.keyOrder, func(k promptKey) bool {
		if k.session != id {
			return false
		}
		delete(a.keys, k)
		return true
	})
}

type promptKey struct {
	session string
	key     string
}

func article(word string) string {
	if word != "" && strings.ContainsRune("AEIOU", rune(word[0])) {
		return "an"
	}
	return "a"
}
