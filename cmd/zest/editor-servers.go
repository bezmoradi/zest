package main

import (
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/configs"
	"github.com/bezmoradi/zest/internal/adapters/frontends/acp"
	"github.com/bezmoradi/zest/internal/adapters/tools/mcp"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const editorNameEnd = "-editor"

func (h *acpHost) servers(fromEditor []acp.MCPServer) ([]mcp.Server, []string, error) {
	if h.iso.isolate {
		if len(h.cfg.EnabledMCPServers()) > 0 || len(fromEditor) > 0 {
			return nil, []string{mcpOffNotice}, nil
		}
		return nil, nil, nil
	}
	editors := make([]mcp.Server, 0, len(fromEditor))
	for _, s := range fromEditor {
		server, err := h.editorServer(s)
		if err != nil {
			return nil, nil, err
		}
		editors = append(editors, server)
	}
	servers, notices := joinServers(mcpServers(h.cfg), editors)
	return servers, notices, nil
}

func (h *acpHost) editorServer(s acp.MCPServer) (mcp.Server, error) {
	if !configs.ValidMCPServerName(s.Name) {
		return mcp.Server{}, &acp.InvalidError{Err: fmt.Errorf("MCP server name %s must be 1 to %d letters, digits or hyphens", quoted(h.sanitizer, s.Name), configs.MCPServerNameMaxBytes)}
	}
	server := mcp.Server{Name: s.Name, Command: s.Command, Args: s.Args, URL: s.URL, StartTimeout: configs.DefaultMCPStartTimeout, CallTimeout: configs.DefaultMCPCallTimeout, Editor: true}
	if s.URL != "" {
		if problem := configs.MCPURLProblem(s.URL); problem != "" {
			return mcp.Server{}, &acp.InvalidError{Err: fmt.Errorf("MCP server %q: url %s", s.Name, problem)}
		}
	}
	for _, e := range s.Env {
		if strings.ContainsAny(e.Name, "=\x00") {
			return mcp.Server{}, &acp.InvalidError{Err: fmt.Errorf("MCP server %q: %s isn't an environment variable name", s.Name, quoted(h.sanitizer, e.Name))}
		}
		server.Env = append(server.Env, e.Name+"="+e.Value)
	}
	for _, hd := range s.Headers {
		server.Headers = append(server.Headers, mcp.Header{Name: hd.Name, Value: hd.Value})
	}
	return server, nil
}

func joinServers(configured, fromEditor []mcp.Server) ([]mcp.Server, []string) {
	taken := map[string]bool{}
	for _, s := range slices.Concat(configured, fromEditor) {
		taken[s.Name] = true
	}
	servers := slices.Clone(configured)
	var given []mcp.Server
	var notices []string
	for _, s := range fromEditor {
		sameName := func(other mcp.Server) bool { return other.Name == s.Name }
		sameServer := func(other mcp.Server) bool { return sameName(other) && startsTheSame(other, s) }
		if slices.ContainsFunc(configured, sameServer) || slices.ContainsFunc(given, sameServer) {
			continue
		}
		renamed := s
		switch {
		case slices.ContainsFunc(configured, sameName):
			renamed.Name = freeServerName(s.Name, editorNameEnd, taken)
			notices = append(notices, fmt.Sprintf("Your config file and the editor both have an MCP server named %s, so the editor's is %s here; both run.", s.Name, renamed.Name))
		case slices.ContainsFunc(given, sameName):
			renamed.Name = freeServerName(s.Name, "", taken)
			notices = append(notices, fmt.Sprintf("The editor has two MCP servers named %s, so the later one is %s here; both run.", s.Name, renamed.Name))
		}
		taken[renamed.Name] = true
		given = append(given, s)
		servers = append(servers, renamed)
	}
	return servers, notices
}

func freeServerName(name, end string, taken map[string]bool) string {
	for n := 1; ; n++ {
		full := end
		if n > 1 {
			full = fmt.Sprintf("%s-%d", end, n)
		}
		candidate := name[:min(len(name), configs.MCPServerNameMaxBytes-len(full))] + full
		if !taken[candidate] {
			return candidate
		}
	}
}

func startsTheSame(a, b mcp.Server) bool {
	return a.Problem == nil && b.Problem == nil && a.URL == b.URL && programPath(a.Command) == programPath(b.Command) && slices.Equal(a.Args, b.Args) && maps.Equal(variablesSet(a), variablesSet(b)) && maps.Equal(headersSent(a), headersSent(b))
}

func variablesSet(server mcp.Server) map[string]string {
	set := make(map[string]string, len(server.Env))
	for _, variable := range server.Env {
		name, value, _ := strings.Cut(variable, "=")
		set[name] = value
	}
	return set
}

func headersSent(server mcp.Server) map[string]string {
	return conversation.HeadersSent(server.Headers, func(h mcp.Header) (string, string) { return h.Name, h.Value })
}

func programPath(command string) string {
	if path, err := exec.LookPath(command); err == nil {
		return path
	}
	return command
}
