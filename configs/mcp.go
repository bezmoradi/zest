package configs

import (
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	DefaultMCPStartTimeout = 30 * time.Second
	DefaultMCPCallTimeout  = 120 * time.Second
	MCPToolNameMaxBytes    = 64
	MCPToolSeparator       = "__"
	MCPServerNameMaxBytes  = 32
	maxMCPArgs             = 256
	maxMCPArgBytes         = 4096
	maxMCPURLBytes         = 2048
	maxMCPClientIDBytes    = 512
	maxMCPDirBytes         = 4096
	maxMCPStartSeconds     = 600
	maxMCPToolNameBytes    = 128
	maxMCPTools            = 500
	headersField           = "headers"
	headerEnvField         = "env"
	headerSchemeField      = "scheme"
	toolsField             = "tools"
	excludeToolsField      = "exclude_tools"
)

var (
	mcpServerName  = regexp.MustCompile(`^[A-Za-z0-9-]{1,32}$`)
	mcpToolName    = regexp.MustCompile(`^[A-Za-z0-9-]{1,32}__[A-Za-z0-9_-]+$`)
	mcpFingerprint = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

const mcpAllowShape = `{ tool = "<server>__<tool>", fingerprint = "<64 hex digits>" }`

type MCPServer struct {
	Name         string
	Command      string
	Args         []string
	Dir          string
	URL          string
	ClientID     string
	Issuer       string
	Headers      []conversation.KeyHeader
	Tools        conversation.ToolChoice
	StartTimeout time.Duration
	CallTimeout  time.Duration
	Enabled      bool
}

func (c Config) EnabledMCPServers() []MCPServer {
	var servers []MCPServer
	for _, s := range c.MCPServers {
		if s.Enabled {
			servers = append(servers, s)
		}
	}
	return servers
}

func (s MCPServer) Remote() bool {
	return s.URL != ""
}

func ValidMCPServerName(name string) bool {
	return len(name) <= MCPServerNameMaxBytes && mcpServerName.MatchString(name)
}

func ValidMCPToolName(name string) bool {
	return len(name) <= MCPToolNameMaxBytes && mcpToolName.MatchString(name)
}

func ValidMCPFingerprint(fingerprint string) bool {
	return mcpFingerprint.MatchString(fingerprint)
}

func (d *userDecoder) mcp(doc map[string]any) error {
	t, err := d.table(doc, "mcp", "servers")
	if err != nil || t == nil {
		return err
	}
	raw, ok := t["servers"]
	if !ok {
		return nil
	}
	servers, ok := raw.(map[string]any)
	if !ok {
		return d.err("mcp.servers must be a table of servers, such as [mcp.servers.github]")
	}
	for _, name := range sortedKeys(servers) {
		if !ValidMCPServerName(name) {
			return d.err("mcp.servers.%s: a server's name must be 1 to %d letters, digits and -, since it starts the names of its tools", Quote(name), MCPServerNameMaxBytes)
		}
		table, ok := servers[name].(map[string]any)
		if !ok {
			return d.err("mcp.servers.%s must be a table, such as [mcp.servers.%s]", name, name)
		}
		server, err := d.mcpServer("mcp.servers."+name, name, table)
		if err != nil {
			return err
		}
		d.user.MCPServers = append(d.user.MCPServers, server)
	}
	return nil
}

func (d *userDecoder) mcpServer(prefix, name string, t map[string]any) (MCPServer, error) {
	if _, ok := t["env"]; ok {
		return MCPServer{}, d.err("unknown key \"env\" in [%s]: a server Zest starts inherits your environment, so set its variables in the shell that starts Zest; a server at a url takes a key through headers, or signs in with `zest mcp login`", prefix)
	}
	if err := d.keys(prefix, t, "command", "args", "cwd", "url", "client_id", "issuer", headersField, toolsField, excludeToolsField, "start_timeout_seconds", "call_timeout_seconds", enabledField); err != nil {
		return MCPServer{}, err
	}
	s := MCPServer{Name: name, StartTimeout: DefaultMCPStartTimeout, CallTimeout: DefaultMCPCallTimeout, Enabled: true}
	command, hasCommand, err := d.text(t, "command")
	if err != nil {
		return MCPServer{}, prefixed(err, prefix+".")
	}
	address, hasURL, err := d.text(t, "url")
	if err != nil {
		return MCPServer{}, prefixed(err, prefix+".")
	}
	switch {
	case hasCommand && hasURL:
		return MCPServer{}, d.err("%s takes command, a program Zest starts, or url, a remote server, not both", prefix)
	case !hasCommand && !hasURL:
		return MCPServer{}, d.err("%s needs command, a program Zest starts, or url, a remote server", prefix)
	case hasCommand:
		if command == "" || len(command) > maxExecutableBytes || strings.ContainsFunc(command, unicode.IsControl) {
			return MCPServer{}, d.err("%s.command must be a program name or path of 1 to %d bytes with no control characters, got %s", prefix, maxExecutableBytes, Quote(command))
		}
		s.Command = command
		if s.Args, err = d.mcpArgs(prefix, t); err != nil {
			return MCPServer{}, err
		}
		if s.Dir, err = d.mcpDir(prefix, t); err != nil {
			return MCPServer{}, err
		}
		for _, key := range []string{"client_id", "issuer", headersField} {
			if _, ok := t[key]; ok {
				return MCPServer{}, d.err("%s.%s is for a remote server, one with url", prefix, key)
			}
		}
	default:
		for _, key := range []string{"args", "cwd"} {
			if _, ok := t[key]; ok {
				return MCPServer{}, d.err("%s.%s is for a program Zest starts, one with command", prefix, key)
			}
		}
		if problem := MCPURLProblem(address); problem != "" {
			return MCPServer{}, d.err("%s.url %s, got %s", prefix, problem, Quote(conversation.ShownURL(address)))
		}
		s.URL = address
		id, ok, err := d.text(t, "client_id")
		if err != nil {
			return MCPServer{}, prefixed(err, prefix+".")
		}
		if ok && (id == "" || len(id) > maxMCPClientIDBytes || !PrintableASCII(id)) {
			return MCPServer{}, d.err("%s.client_id must be 1 to %d printable ASCII characters, got %s", prefix, maxMCPClientIDBytes, Quote(id))
		}
		s.ClientID = id
		if s.Issuer, err = d.mcpIssuer(prefix, t, s.ClientID); err != nil {
			return MCPServer{}, err
		}
		if s.Headers, err = d.mcpHeaders(prefix+"."+headersField, t); err != nil {
			return MCPServer{}, err
		}
	}
	if s.Tools.Only, err = d.mcpServerTools(prefix, toolsField, t); err != nil {
		return MCPServer{}, err
	}
	if s.Tools.Except, err = d.mcpServerTools(prefix, excludeToolsField, t); err != nil {
		return MCPServer{}, err
	}
	if s.Tools.TwoWays() {
		return MCPServer{}, d.err("%s takes %s, the only ones to offer, or %s, the ones to leave out, not both", prefix, toolsField, excludeToolsField)
	}
	start, err := d.whole(t, "start_timeout_seconds", 1, maxMCPStartSeconds, "seconds")
	if err != nil {
		return MCPServer{}, prefixed(err, prefix+".")
	}
	if start > 0 {
		s.StartTimeout = time.Duration(start) * time.Second
	}
	call, err := d.whole(t, "call_timeout_seconds", 1, MaxTimeoutSeconds, "seconds")
	if err != nil {
		return MCPServer{}, prefixed(err, prefix+".")
	}
	if call > 0 {
		s.CallTimeout = time.Duration(call) * time.Second
	}
	enabled, err := d.flag(t, enabledField)
	if err != nil {
		return MCPServer{}, prefixed(err, prefix+".")
	}
	if enabled != nil {
		s.Enabled = *enabled
	}
	return s, nil
}

func (d *userDecoder) mcpArgs(prefix string, t map[string]any) ([]string, error) {
	raw, ok := t["args"]
	if !ok {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok || len(list) > maxMCPArgs {
		return nil, d.err("%s.args must be an array of at most %d strings", prefix, maxMCPArgs)
	}
	args := make([]string, 0, len(list))
	for i, item := range list {
		arg, ok := item.(string)
		if !ok || len(arg) > maxMCPArgBytes || strings.ContainsRune(arg, 0) {
			return nil, d.err("%s.args item %d must be a string of at most %d bytes with no NUL character", prefix, i+1, maxMCPArgBytes)
		}
		args = append(args, arg)
	}
	return args, nil
}

func (d *userDecoder) mcpDir(prefix string, t map[string]any) (string, error) {
	dir, ok, err := d.text(t, "cwd")
	if err != nil {
		return "", prefixed(err, prefix+".")
	}
	if ok && (!filepath.IsAbs(dir) || len(dir) > maxMCPDirBytes || strings.ContainsFunc(dir, unicode.IsControl)) {
		return "", d.err("%s.cwd must be an absolute path to the folder the server starts in, of at most %d bytes with no control characters, got %s", prefix, maxMCPDirBytes, Quote(dir))
	}
	return dir, nil
}

func (d *userDecoder) mcpIssuer(prefix string, t map[string]any, clientID string) (string, error) {
	issuer, ok, err := d.text(t, "issuer")
	switch {
	case err != nil:
		return "", prefixed(err, prefix+".")
	case !ok:
		return "", nil
	case clientID == "":
		return "", d.err("%s.issuer names the sign-in server of a client_id, and there is no client_id", prefix)
	}
	if problem := MCPURLProblem(issuer); problem != "" {
		return "", d.err("%s.issuer %s, got %s", prefix, problem, Quote(conversation.ShownURL(issuer)))
	}
	return issuer, nil
}

func (d *userDecoder) mcpHeaders(where string, t map[string]any) ([]conversation.KeyHeader, error) {
	raw, ok := t[headersField]
	if !ok {
		return nil, nil
	}
	table, ok := raw.(map[string]any)
	if !ok {
		return nil, d.err("%s must be a table of header names, such as { Authorization = { env = \"A_KEY\", scheme = \"Bearer\" } }", where)
	}
	if len(table) == 0 {
		return nil, d.err("%s is empty, so the server would get no key; leave headers out if it needs none", where)
	}
	if err := conversation.CheckKeyHeaderCount(len(table)); err != nil {
		return nil, d.err("%s %s", where, err)
	}
	headers := make([]conversation.KeyHeader, 0, len(table))
	for _, name := range sortedKeys(table) {
		switch {
		case !headerName(name):
			return nil, d.err("%s holds a name that isn't an HTTP header name: use %s", where, headerNameCharacters)
		case conversation.ReservedHeader(name):
			return nil, d.err("%s can't set %s: Zest or HTTP sets that header itself", where, name)
		case slices.ContainsFunc(headers, func(h conversation.KeyHeader) bool { return strings.EqualFold(h.Name, name) }):
			return nil, d.err("%s names %s twice: the case of its letters makes no difference", where, name)
		}
		header, err := d.mcpHeader(where+"."+name, name, table[name])
		if err != nil {
			return nil, err
		}
		headers = append(headers, header)
	}
	return headers, nil
}

func (d *userDecoder) mcpHeader(where, name string, raw any) (conversation.KeyHeader, error) {
	fields, isTable := raw.(map[string]any)
	if isTable {
		if err := d.entryKeys(where, fields, headerEnvField, headerSchemeField); err != nil {
			return conversation.KeyHeader{}, err
		}
	}
	env, given := fields[headerEnvField]
	if !given {
		return conversation.KeyHeader{}, d.err("%s can't be used: write { env = \"A_KEY\" }, the environment variable that holds the key, with scheme = \"Bearer\" for a word before it; the key itself never goes into this file", where)
	}
	variable, isText := env.(string)
	if !isText || !conversation.ValidKeyVariable(variable) {
		return conversation.KeyHeader{}, d.err("%s.%s must be the name of an environment variable, 1 to %d capital letters, digits and _ that don't start with a digit, never the key itself", where, headerEnvField, conversation.MaxKeyVariableBytes)
	}
	header := conversation.KeyHeader{Name: name, Variable: variable}
	if word, given := fields[headerSchemeField]; given {
		if header.Scheme, isText = word.(string); !isText || !conversation.ValidHeaderScheme(header.Scheme) {
			return conversation.KeyHeader{}, d.err("%s.%s must be one word of 1 to %d letters and -, such as \"Bearer\"; Zest puts the space behind it", where, headerSchemeField, conversation.MaxHeaderSchemeBytes)
		}
	}
	return header, nil
}

func checkKeyVariables(path string, servers []MCPServer, secrets []conversation.SecretVariable) error {
	for _, server := range servers {
		for _, header := range server.Headers {
			if other, taken := header.TakesAnother(secrets); taken {
				return userError(path, "%s.%s.%s.%s.%s can't be %s: that variable is for %s, which Zest sends nowhere else; if the server really needs that key, put it in a variable of its own", mcpServersKey, server.Name, headersField, header.Name, headerEnvField, other.Name, other.For)
			}
		}
	}
	return nil
}

func headersValue(headers []conversation.KeyHeader) string {
	shown := make([]string, len(headers))
	for i, h := range headers {
		fields := headerEnvField + " = " + Quote(h.Variable)
		if h.Scheme != "" {
			fields += ", " + headerSchemeField + " = " + Quote(h.Scheme)
		}
		shown[i] = tomlKey(h.Name) + " = { " + fields + " }"
	}
	return "{ " + strings.Join(shown, ", ") + " }"
}

func (d *userDecoder) mcpServerTools(prefix, key string, t map[string]any) ([]string, error) {
	raw, ok := t[key]
	if !ok {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok || len(list) > maxMCPTools {
		return nil, d.err("%s.%s must be an array of at most %d tool names", prefix, key, maxMCPTools)
	}
	if len(list) == 0 {
		if key == excludeToolsField {
			return nil, d.err("%s.%s is empty; leave the key out to offer every tool", prefix, key)
		}
		return nil, d.err("%s.%s is empty, which would offer none of the server's tools; leave tools out to offer them all", prefix, key)
	}
	tools := make([]string, 0, len(list))
	for i, item := range list {
		name, ok := item.(string)
		if !ok || name == "" || len(name) > maxMCPToolNameBytes || !PrintableASCII(name) {
			return nil, d.err("%s.%s item %d must be a tool name as the server gives it, 1 to %d printable ASCII characters with no spaces, got %s", prefix, key, i+1, maxMCPToolNameBytes, show(item))
		}
		if slices.Contains(tools, name) {
			return nil, d.err("%s.%s names %s twice", prefix, key, Quote(name))
		}
		tools = append(tools, name)
	}
	return tools, nil
}

func MCPURLProblem(address string) string {
	u, err := url.Parse(address)
	switch {
	case address == "" || len(address) > maxMCPURLBytes || !PrintableASCII(address):
		return fmt.Sprintf("must be a web address of 1 to %d printable ASCII characters", maxMCPURLBytes)
	case err != nil && strings.Contains(address, "://"):
		return conversation.UnreadableURL(address)
	case err != nil || u.Host == "" || u.Opaque != "":
		return "must be a whole web address, such as https://example.com/mcp"
	case u.User != nil:
		return "must not hold a user name or password"
	case u.Fragment != "" || strings.Contains(address, "#"):
		return "must not hold a fragment (#...)"
	case u.Scheme == "https":
		return ""
	case u.Scheme == "http" && loopbackHost(u.Hostname()):
		return ""
	}
	return "must be an https address, or http only on this machine: localhost or a loopback address, such as 127.0.0.1 or [::1]"
}

func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func PrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x21 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

func (d *userDecoder) mcpTools(t map[string]any) ([]permission.MCPAllowEntry, error) {
	raw, ok := t["allow_mcp_tools"]
	if !ok {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, d.err("permissions.allow_mcp_tools must be an array of tables %s; `zest mcp list` shows each tool's fingerprint", mcpAllowShape)
	}
	entries := make([]permission.MCPAllowEntry, 0, len(list))
	for i, item := range list {
		where := fmt.Sprintf("permissions.allow_mcp_tools item %d", i+1)
		table, ok := item.(map[string]any)
		if !ok {
			return nil, d.err("%s must be a table %s, got %s; `zest mcp list` shows each tool's fingerprint", where, mcpAllowShape, show(item))
		}
		if err := d.entryKeys(where, table, "tool", "fingerprint"); err != nil {
			return nil, err
		}
		tool, err := d.requiredText(where, table, "tool")
		if err != nil {
			return nil, err
		}
		if !ValidMCPToolName(tool) {
			return nil, d.err("%s: tool must be a tool name <server>%s<tool> of at most %d letters, digits, _ and -, got %s", where, MCPToolSeparator, MCPToolNameMaxBytes, Quote(tool))
		}
		fingerprint, err := d.requiredText(where, table, "fingerprint")
		if err != nil {
			return nil, err
		}
		if !ValidMCPFingerprint(fingerprint) {
			return nil, d.err("%s: fingerprint must be the 64 lowercase hex digits `zest mcp list` shows for %s, got %s", where, tool, Quote(fingerprint))
		}
		if _, twice := permission.FindMCPAllow(entries, tool); twice {
			return nil, d.err("permissions.allow_mcp_tools names %s twice", Quote(tool))
		}
		entries = append(entries, permission.MCPAllowEntry{Tool: tool, Fingerprint: fingerprint})
	}
	return entries, nil
}
