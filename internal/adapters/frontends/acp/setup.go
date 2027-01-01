package acp

import (
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	instructions "github.com/bezmoradi/zest/internal/core/instructions/domain"
	session "github.com/bezmoradi/zest/internal/core/session/domain"
)

const (
	listPage     = 100
	cursorPrefix = "offset:"
)

type respondFirst struct {
	result any
	then   func()
}

func hostError(err error, id string) error {
	var fixed *session.FixedSettingError
	var invalid *InvalidError
	switch {
	case errors.Is(err, context.Canceled):
		return newError(codeCancelled, "Request cancelled: it was stopped before it finished")
	case errors.Is(err, session.ErrNotFound), errors.Is(err, session.ErrInvalidID):
		return sessionNotFound(id)
	case errors.As(err, &fixed), errors.As(err, &invalid), errors.Is(err, session.ErrLocked):
		return invalidParams("Invalid params: %s", err.Error())
	}
	return newError(codeInternal, "Internal error: %s", err.Error())
}

func rootParam(cwd *string, method string) (string, error) {
	if cwd == nil {
		return "", invalidParams("Invalid params: %s needs cwd", method)
	}
	if !filepath.IsAbs(*cwd) {
		return "", invalidParams("Invalid params: cwd must be an absolute path, got %q", *cwd)
	}
	root, err := filepath.EvalSymlinks(filepath.Clean(*cwd))
	if err != nil {
		return "", invalidParams("Invalid params: cwd %q can't be used: %v", *cwd, err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", invalidParams("Invalid params: cwd %q can't be used: %v", *cwd, err)
	}
	if !info.IsDir() {
		return "", invalidParams("Invalid params: cwd %q isn't a folder", *cwd)
	}
	return root, nil
}

func mcpParams(list []mcpServerParam) ([]MCPServer, error) {
	var out []MCPServer
	for i, p := range list {
		if p.Name == "" {
			return nil, invalidParams("Invalid params: MCP server %d has no name", i+1)
		}
		server := MCPServer{Name: p.Name}
		switch p.Type {
		case "stdio":
			if !filepath.IsAbs(p.Command) {
				return nil, invalidParams("Invalid params: MCP server %q: command must be an absolute path, got %q", p.Name, p.Command)
			}
			server.Command, server.Args = p.Command, p.Args
			pairs, err := pairList(p.Env, p.Name, "env")
			if err != nil {
				return nil, err
			}
			server.Env = pairs
		case "http":
			if p.URL == "" {
				return nil, invalidParams("Invalid params: MCP server %q has no url", p.Name)
			}
			server.URL = p.URL
			pairs, err := pairList(p.Headers, p.Name, "headers")
			if err != nil {
				return nil, err
			}
			server.Headers = pairs
		default:
			return nil, invalidParams("Invalid params: MCP server %q uses the %q transport; `zest acp` takes stdio and http", p.Name, p.Type)
		}
		out = append(out, server)
	}
	return out, nil
}

func pairList(list []nameValue, server, field string) ([]Pair, error) {
	out := make([]Pair, 0, len(list))
	for _, nv := range list {
		if nv.Name == nil || nv.Value == nil || *nv.Name == "" {
			return nil, invalidParams("Invalid params: MCP server %q: every %s entry needs a name and a value", server, field)
		}
		out = append(out, Pair{Name: *nv.Name, Value: *nv.Value})
	}
	return out, nil
}

func (a *Agent) register(s *sess) error {
	a.mu.Lock()
	stopped := a.stopped
	if !stopped {
		a.sessions[s.id] = s
	}
	a.mu.Unlock()
	s.start()
	if stopped {
		s.close()
		return errClosed
	}
	return nil
}

func (a *Agent) unregister(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, id)
}

func (a *Agent) newSession(ctx context.Context, params jsontext.Value) (any, error) {
	var p newParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, invalidParams("Invalid params: %v", err)
	}
	root, err := rootParam(p.Cwd, "session/new")
	if err != nil {
		return nil, err
	}
	servers, err := mcpParams(p.MCPServers)
	if err != nil {
		return nil, err
	}
	if err := a.requireAuth(ctx); err != nil {
		return nil, err
	}
	s := newSess(a, root, servers)
	host, err := a.cfg.Host.New(ctx, Setup{Root: root, MCPServers: servers, Sink: s, Prompter: s, Asker: s, TakesForms: a.takesForms})
	if err != nil {
		return nil, hostError(err, "")
	}
	s.attach(host.Info.ID, host)
	for _, n := range host.Notices {
		s.notice("info", n)
	}
	if err := a.register(s); err != nil {
		return nil, err
	}
	return respondFirst{
		result: setupResult{SessionID: s.id, ConfigOptions: s.configOptions(), Commands: s.available()},
		then:   s.release,
	}, nil
}

func (a *Agent) resumeSession(ctx context.Context, params jsontext.Value) (any, error) {
	var p resumeParams
	if err := json.Unmarshal(params, &p); err != nil || p.SessionID == nil {
		return nil, invalidParams("Invalid params: session/resume needs sessionId and cwd")
	}
	id := *p.SessionID
	root, err := rootParam(p.Cwd, "session/resume")
	if err != nil {
		return nil, err
	}
	replay, err := replayParam(p.ReplayFrom)
	if err != nil {
		return nil, err
	}
	servers, err := mcpParams(p.MCPServers)
	if err != nil {
		return nil, err
	}
	if err := a.requireAuth(ctx); err != nil {
		return nil, err
	}
	if s := a.active(id); s != nil {
		return s.resync(root, servers, replay)
	}
	s := newSess(a, root, servers)
	host, err := a.cfg.Host.Resume(ctx, id, Setup{Root: root, MCPServers: servers, Sink: s, Prompter: s, Asker: s, TakesForms: a.takesForms})
	if err != nil {
		return nil, hostError(err, id)
	}
	s.attach(id, host)
	if replay {
		s.replay(host.Entries)
	}
	s.release()
	for _, n := range host.Notices {
		s.notice("info", n)
	}
	s.sendNow(stateUpdate{SessionUpdate: "state_update", State: stateIdle})
	s.syncInfo(host.Entries)
	if err := a.register(s); err != nil {
		return nil, err
	}
	return setupResult{ConfigOptions: s.configOptions(), Commands: s.available()}, nil
}

func replayParam(raw jsontext.Value) (bool, error) {
	if raw == nil || raw.Kind() == 'n' {
		return false, nil
	}
	var r replayFrom
	if err := json.Unmarshal(raw, &r); err != nil || r.Type == nil {
		return false, invalidParams("Invalid params: replayFrom must be an object with a type")
	}
	if *r.Type != "start" {
		return false, invalidParams("Invalid params: `zest acp` can replay only from the start, not from %q", *r.Type)
	}
	return true, nil
}

func (s *sess) resync(root string, servers []MCPServer, replay bool) (any, error) {
	if root != s.root {
		return nil, invalidParams("Invalid params: session %s belongs to %s, not %s", s.id, s.root, root)
	}
	if !slices.EqualFunc(servers, s.servers, sameServer) {
		return nil, invalidParams("Invalid params: session %s is already active on this connection with other MCP servers; close it first to change them", s.id)
	}
	s.mu.Lock()
	s.released = false
	s.mu.Unlock()
	if replay {
		loaded, err := s.a.cfg.Host.Transcript(s.id)
		if err != nil {
			s.release()
			return nil, hostError(err, s.id)
		}
		s.replay(loaded.Entries)
	}
	s.release()
	s.sendNow(stateUpdate{SessionUpdate: "state_update", State: s.currentState()})
	return setupResult{ConfigOptions: s.configOptions(), Commands: s.available()}, nil
}

func sameServer(a, b MCPServer) bool {
	return a.Name == b.Name && a.Command == b.Command && a.URL == b.URL && slices.Equal(a.Args, b.Args) && slices.Equal(a.Env, b.Env) && maps.Equal(headersSent(a), headersSent(b))
}

func headersSent(server MCPServer) map[string]string {
	return conversation.HeadersSent(server.Headers, func(h Pair) (string, string) { return h.Name, h.Value })
}

func (s *sess) syncInfo(entries []session.Entry) {
	for _, e := range entries {
		if userPrompt(e) {
			s.sendNow(infoUpdate{SessionUpdate: "session_info_update", Title: s.a.title(e.Prompt(instructions.StripBlocks))})
			break
		}
	}
	s.mu.Lock()
	spent := s.spent
	s.mu.Unlock()
	if spent.CostMicroUSD > 0 || spent.CostUnknown {
		s.sendNow(costUpdate(spent))
	}
}

func (a *Agent) title(firstPrompt string) string {
	return session.FirstLine(a.cfg.Sanitizer.Prose(session.FirstLine(firstPrompt, 0)), titleRunes)
}

func (a *Agent) listSessions(_ context.Context, params jsontext.Value) (any, error) {
	var p listParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, invalidParams("Invalid params: %v", err)
	}
	root := ""
	if p.Cwd != nil {
		if !filepath.IsAbs(*p.Cwd) {
			return nil, invalidParams("Invalid params: cwd must be an absolute path, got %q", *p.Cwd)
		}
		root = filepath.Clean(*p.Cwd)
		if resolved, err := filepath.EvalSymlinks(root); err == nil {
			root = resolved
		}
	}
	offset := 0
	if p.Cursor != nil {
		n, ok := parseCursor(*p.Cursor)
		if !ok {
			return nil, invalidParams("Invalid params: the cursor isn't one session/list returned")
		}
		offset = n
	}
	summaries, err := a.cfg.Host.List()
	if err != nil {
		return nil, newError(codeInternal, "Internal error: listing the sessions: %s", err.Error())
	}
	var matched []session.Summary
	for _, sum := range summaries {
		if sum.Unreadable == nil && (root == "" || sum.Root == root) {
			matched = append(matched, sum)
		}
	}
	result := listResult{Sessions: []sessionInfo{}}
	if offset > len(matched) {
		return nil, invalidParams("Invalid params: the cursor is past the end of the list")
	}
	end := min(offset+listPage, len(matched))
	for _, sum := range matched[offset:end] {
		info := sessionInfo{SessionID: sum.ID, Cwd: sum.Root, Title: a.title(sum.FirstPrompt)}
		if !sum.LastActivity.IsZero() {
			info.UpdatedAt = sum.LastActivity.UTC().Format(time.RFC3339)
		}
		result.Sessions = append(result.Sessions, info)
	}
	if end < len(matched) {
		result.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(cursorPrefix + strconv.Itoa(end)))
	}
	return result, nil
}

func parseCursor(cursor string) (int, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, false
	}
	digits, ok := strings.CutPrefix(string(raw), cursorPrefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	return n, err == nil && n >= 0
}

func (a *Agent) closeSession(_ context.Context, params jsontext.Value) (any, error) {
	var p sessionRef
	if err := json.Unmarshal(params, &p); err != nil || p.SessionID == nil {
		return nil, invalidParams("Invalid params: session/close needs sessionId")
	}
	if s := a.active(*p.SessionID); s != nil {
		s.close()
		a.unregister(*p.SessionID)
	}
	return empty{}, nil
}

func (a *Agent) deleteSession(_ context.Context, params jsontext.Value) (any, error) {
	var p sessionRef
	if err := json.Unmarshal(params, &p); err != nil || p.SessionID == nil {
		return nil, invalidParams("Invalid params: session/delete needs sessionId")
	}
	id := *p.SessionID
	if s := a.active(id); s != nil {
		s.close()
		a.unregister(id)
	}
	err := a.cfg.Host.Delete(id)
	if err != nil && !errors.Is(err, session.ErrNotFound) && !errors.Is(err, session.ErrInvalidID) {
		return nil, hostError(err, id)
	}
	a.forgetKeys(id)
	return empty{}, nil
}
