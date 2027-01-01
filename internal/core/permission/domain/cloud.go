package domain

import (
	"regexp"
	"slices"
	"strings"

	"github.com/bezmoradi/zest/internal/core/permission/domain/asks"
)

const (
	graphqlEndpoint = "graphql"
	graphqlMutation = "mutation"
	graphqlQuery    = "query"
	registryGroup   = "acr"
	configGroup     = "config"
	deleteFlag      = "--delete"
	shortestDelete  = "--del"
	groupedVerb     = 2
)

var (
	HoldTerraform   = asks.Cloud.Reason("it changes or destroys infrastructure")
	HoldCluster     = asks.Cloud.Reason("it can change a cluster")
	HoldGitHub      = asks.Cloud.Reason("it can change something on GitHub")
	HoldCloudDelete = asks.Cloud.Reason("it deletes something in the cloud")
	HoldAddOn       = asks.Downloads.Reason("it installs or runs an add-on of this tool")
)

type cloudTool struct {
	hold     asks.Reason
	values   []string
	flags    []string
	runsRest []string
	attached bool
	groups   bool
	helps    bool
	named    bool
	judge    func(call cloudCall) cloudVerdict
}

type cloudVerdict int

const (
	cloudUnclear cloudVerdict = iota
	cloudReads
	cloudChanges
	cloudAddsOn
)

type cloudWord struct {
	text     string
	doubtful bool
}

func (w cloudWord) certain() bool {
	return !w.doubtful && !Unread(w.text)
}

func (w cloudWord) pastStage() bool {
	return w.certain() && !slices.Contains(groupStages, strings.ToLower(w.text))
}

type cloudCall struct {
	tool   cloudTool
	args   []string
	ops    []cloudWord
	fed    bool
	dashed bool
}

var cloudTools = map[string]cloudTool{
	"terraform": {hold: HoldTerraform, attached: true, judge: judgeTerraform},
	"tofu":      {hold: HoldTerraform, attached: true, judge: judgeTerraform},
	"kubectl": {hold: HoldCluster, judge: judgeKubectl, runsRest: []string{"exec"}, flags: []string{
		"--insecure-skip-tls-verify", "--match-server-version", "--warnings-as-errors", "--disable-compression", "-A", "--all-namespaces", "--all", "--force", "--now", "--wait", "-R", "--recursive",
		"--server-side", "--overwrite", "--force-conflicts", "--prune", "-i", "--stdin", "-t", "--tty", "--rm", "--ignore-not-found", "--save-config",
		"--ignore-daemonsets", "--delete-emptydir-data", "--disable-eviction", "--allow-missing-template-keys", "--show-managed-fields",
	}, values: []string{
		"-n", "--namespace", "--context", "--cluster", "--kubeconfig", "-s", "--server", "--user", "--username", "--password", "--token", "--as", "--as-group", "--as-uid",
		"--cache-dir", "--certificate-authority", "--client-certificate", "--client-key", "--request-timeout", "--tls-server-name", "--profile", "--profile-output", "-v", "--v", "--vmodule", "--kuberc",
	}},
	"helm": {hold: HoldCluster, judge: judgeHelm, flags: []string{
		"--debug", "--kube-insecure-skip-tls-verify", "-i", "--install", "--wait", "--wait-for-jobs", "--atomic", "--create-namespace", "--reuse-values", "--reset-values", "--reset-then-reuse-values",
		"--force", "--devel", "--cleanup-on-fail", "--no-hooks", "--dependency-update", "--skip-crds", "-g", "--generate-name", "--hide-secret", "--hide-notes",
		"--take-ownership", "--keep-history", "--verify", "--recreate-pods", "--force-conflicts", "--force-replace", "--rollback-on-failure", "--render-subchart-notes",
		"--disable-openapi-validation", "--skip-schema-validation", "--enable-dns", "--pass-credentials", "--insecure-skip-tls-verify", "--plain-http", "--replace",
	}, values: []string{
		"-n", "--namespace", "--kube-context", "--kubeconfig", "--kube-apiserver", "--kube-as-user", "--kube-as-group", "--kube-ca-file", "--kube-token", "--kube-tls-server-name",
		"--registry-config", "--repository-cache", "--repository-config", "--burst-limit", "--qps", "--content-cache", "--color", "--colour",
	}},
	"gh": {hold: HoldGitHub, groups: true, judge: judgeGitHub, runsRest: []string{"ssh", "exec"}, flags: []string{
		"--fill", "--fill-first", "--fill-verbose", "-d", "--draft", "-w", "--web", "--no-maintainer-edit",
		"--squash", "--merge", "--rebase", "--auto", "--disable-auto", "--admin", "--delete-branch", "--yes", "--clobber", "--prerelease", "--generate-notes", "--public", "--private",
	}, values: []string{"-R", "--repo", "--hostname", "-c", "--codespace", "--json", "--jq", "--template"}},
	"aws": {hold: HoldCloudDelete, groups: true, judge: judgeAWS, flags: []string{
		"--debug", "--no-verify-ssl", "--no-paginate", "--no-sign-request", "--no-cli-pager", "--cli-auto-prompt", "--no-cli-auto-prompt",
		"--recursive", "--quiet", "--only-show-errors", "--no-progress", "--delete", "--exact-timestamps", "--size-only", "--follow-symlinks", "--no-follow-symlinks", "--force",
		"--no-guess-mime-type", "--ignore-glacier-warnings", "--force-glacier-transfer",
	}, values: []string{
		"--profile", "--region", "--output", "--endpoint-url", "--query", "--color", "--ca-bundle", "--cli-read-timeout", "--cli-connect-timeout", "--cli-binary-format",
	}},
	"gcloud": {hold: HoldCloudDelete, helps: true, judge: judgeGrouped, runsRest: groupRunsRest, flags: []string{"-q", "--quiet", "--log-http", "--no-log-http", "--user-output-enabled", "--no-user-output-enabled", "--async"}, values: []string{
		"--project", "--account", "--billing-project", "--configuration", "--flags-file", "--format", "--filter", "--impersonate-service-account", "--access-token-file", "--verbosity", "--trace-token",
		"--region", "--zone", "--location",
	}},
	"az": {hold: HoldCloudDelete, helps: true, named: true, judge: judgeAzure, runsRest: groupRunsRest, flags: []string{"--debug", "--verbose", "--only-show-errors", "-y", "--yes", "--no-wait"}, values: []string{
		"--subscription", "-o", "--output", "--query", "-n", "--name", "-g", "--resource-group",
	}},
}

var (
	helpFlags        = []string{"--help", "-help", "-h"}
	terraformChanges = []string{"apply", "destroy"}
	kubectlReads     = []string{
		"get", "describe", "logs", "top", "explain", "diff", "events", "wait", "version", "cluster-info", "api-resources", "api-versions", "options", "completion", "help",
		"config", "kustomize", "plugin", "port-forward", "proxy",
	}
	kubectlGroupReads = map[string][]string{"auth": {"can-i", "whoami"}, "rollout": {"status", "history"}, "apply": {"view-last-applied"}}
	helmReads         = []string{
		"list", "ls", "get", "status", "history", "hist", "show", "inspect", "search", "template", "lint", "version", "env", "verify", "completion", "help", "diff",
		"dependency", "dep", "dependencies", "package", "create", "pull", "fetch", "repo", "registry", "unittest",
	}
	helmPlugins      = []string{"plugin", "plugins"}
	helmPluginReads  = []string{"list", "ls", "uninstall", "remove", "rm", "package", "verify"}
	dryRunValues     = []string{"", "client", "server", "true"}
	ghReads          = []string{"status", "version", "help", "browse", "search", "auth", "config", "alias", "completion", "co", "licenses"}
	ghExtensions     = []string{"extension", "extensions", "ext"}
	ghExtensionReads = []string{"list", "ls", "search", "browse", "create", "remove"}
	ghCodespaces     = []string{"codespace", "cs"}
	ghShared         = []string{"list", "ls", "view", "status", "diff", "checks", "watch", "download", "clone", "checkout", "co", "verify", "verify-asset"}
	ghGroups         = map[string][]string{
		"pr": nil, "issue": nil, "repo": {"set-default", "gitignore", "license"}, "run": nil, "release": nil, "gist": nil, "workflow": nil, "cache": nil, "secret": nil, "variable": {"get"},
		"ruleset": {"check"}, "rs": {"check"}, "org": nil, "project": {"field-list", "item-list"}, "ssh-key": nil, "gpg-key": nil, "attestation": {"trusted-root"}, "at": {"trusted-root"},
		"codespace": {"ports", "logs"}, "cs": {"ports", "logs"},
	}
	ghListed = map[string][]string{"label": {"list", "ls"}, "agent-task": {"list", "view"}, "agent-tasks": {"list", "view"}, "agent": {"list", "view"}, "agents": {"list", "view"}}
	ghKept   = map[string][]string{"deploy-key": {"list", "ls"}, "autolink": {"list", "ls", "view"}}
	ghAPI    = options{
		exact: true,
		short: table(map[option][]byte{optFlag: []byte("i"), optValue: []byte("Hqpt"), optMethod: []byte("X"), optField: []byte("fF")}),
		long: table(map[option][]string{
			optFlag:   {"include", "paginate", "silent", "slurp", "verbose"},
			optValue:  {"cache", "header", "hostname", "jq", "preview", "template"},
			optMethod: {"method"},
			optField:  {"field", "raw-field"},
			optBody:   {"input"},
		}),
	}
	azRest = options{
		short: table(map[option][]byte{optValue: []byte("buo"), optMethod: []byte("m")}),
		long: table(map[option][]string{
			optFlag:   {"debug", "only-show-errors", "skip-authorization-header", "verbose"},
			optValue:  {"body", "headers", "output", "output-file", "query", "resource", "subscription", "uri", "uri-parameters", "url", "url-parameters"},
			optMethod: {"method"},
		}),
	}
	ghGets          = []string{"GET", "HEAD"}
	awsQuiet        = []string{"describe", "get", "list", "head", "wait", "cancel", "search", "test", "validate"}
	cloudDeletes    = []string{"delete", "deletion", "terminate", "remove", "deregister", "purge", "destroy", "drop", "clear", "flush", "rm", "rb"}
	groupQuiet      = []string{"describe", "list", "show", "help"}
	groupStages     = []string{"alpha", "beta", "preview"}
	groupsLikeVerbs = []string{"snapshot", "backup", "scale", "lock", "query", "set-definition"}
	groupVerbStarts = []string{"get", "set", "add", "update", "create", "list", "show", "describe", "check", "print", "generate", "search", "activate", "analyze", "classify", "detect", "recognize"}
	groupFirstVerbs = []string{"login", "logout", "init", "info", "version", "configure", "upgrade", "find", "ssh"}
	groupVerbs      = []string{
		"deploy", "submit", "ssh", "scp", "start", "stop", "restart", "start-iap-tunnel", "login", "build", "up", "run", "invoke", "call", "execute", "enable", "disable",
		"publish", "upload", "download", "upload-batch", "download-batch", "cp", "cat", "ls", "read", "tail", "access", "connect", "wait", "import", "export", "resize", "encrypt", "decrypt", "validate", "what-if", "configure-docker",
		"exists", "log", "rsync", "du", "pull", "push", "patch", "upgrade", "config-zip", "checkout", "clone", "restore", "rollback", "promote", "failover", "swap", "scale",
		"reset", "renew", "regenerate", "approve", "cancel", "ack", "query", "tag",
		"suspend", "resume", "move", "attach-disk", "detach-disk", "attach", "detach", "snapshot", "pause", "drain", "browse", "migrate", "predict", "raw-predict", "redeploy", "reapply", "deallocate",
		"open-port", "reset-windows-password", "enable-addons", "disable-addons", "replace", "proxy", "rename", "backup", "recover", "rotate", "sign", "verify", "peek", "put", "assign", "undelete",
		"config-ssh", "test-iam-permissions", "simulate-maintenance-event", "tail-serial-port-output", "install-cli", "exec", "diff", "rewrite", "promote-replica", "lint-condition", "stream-logs",
		"register", "capture", "generalize", "convert", "copy", "summarize", "monitor-events", "tunnel", "rdp", "execute-sql", "sign-url", "hash", "lock", "unlock", "load", "reimage", "seek",
		"asymmetric-sign", "asymmetric-decrypt", "mac-sign", "mac-verify", "start-update", "wait-until", "wait-until-stable", "modify-push-config", "modify-message-ack-deadline", "invalidate-cdn-cache", "recreate-instances", "connect-to-serial-port", "archive",
		"diagnose", "evaluate", "translate", "assess-patches", "install-patches", "perform-maintenance",
	}
	groupRunsRest = []string{"ssh", "submit", "start-iap-tunnel", "local-run"}
)

var variable = regexp.MustCompile(`\$(\w+|\{[^{}]*\})`)

func (s Spot) cloudHold(name string, call Call) Hold {
	tool, ok := cloudTools[name]
	if !ok {
		return Hold{}
	}
	seen := readCloud(tool, call)
	if seen.asksHelp() {
		return Hold{}
	}
	switch tool.judge(seen) {
	case cloudReads:
		if !slices.ContainsFunc(seen.args, bracesHoldOption) {
			return Hold{}
		}
	case cloudChanges:
		return s.hold(tool.hold, call.shown(call.Words))
	case cloudAddsOn:
		return s.hold(HoldAddOn, call.shown(call.Words))
	case cloudUnclear:
	}
	if hold := s.hold(HoldUnreadCommand, call.shown(call.Words)); hold.Asks() {
		return hold
	}
	if seen.namesChange() {
		return s.hold(tool.hold, call.shown(call.Words))
	}
	return Hold{}
}

func (c cloudCall) namesChange() bool {
	return slices.ContainsFunc(c.ops, func(w cloudWord) bool {
		first, _, _ := strings.Cut(strings.ToLower(w.text), "-")
		return !Unread(w.text) && (slices.Contains(terraformChanges, first) || slices.Contains(cloudDeletes, first))
	})
}

func readCloud(tool cloudTool, call Call) cloudCall {
	c := cloudCall{tool: tool, args: call.Words[1:], fed: call.Args.Kind != InputNone}
	if at := slices.Index(c.args, "--"); at >= 0 {
		c.args, c.dashed = c.args[:at], true
	}
	doubtful := false
	for i := 0; i < len(c.args); i++ {
		a := c.args[i]
		if start := opening(a); len(start) < 2 || start[0] != '-' {
			c.ops = append(c.ops, cloudWord{text: readable(a), doubtful: doubtful})
			doubtful = false
			continue
		}
		doubtful = false
		switch {
		case tool.standsAlone(a):
		case Unread(a):
			c.ops = append(c.ops, cloudWord{text: a})
		case slices.Contains(tool.values, a):
			i++
			if value := wordAt(c.args, i); bracesExpand(value) {
				c.ops = append(c.ops, cloudWord{text: value})
			}
		default:
			doubtful = !tool.attached
		}
	}
	return c
}

func bracesExpand(word string) bool {
	return Unread(word) && BraceExpands(outsideQuotes(variable.ReplaceAllString(Written(word), "")))
}

func outsideQuotes(text string) string {
	var b strings.Builder
	quote := byte(0)
	for i := 0; i < len(text); i++ {
		switch letter := text[i]; {
		case letter == '\\' && quote != '\'':
			i++
		case quote == 0 && (letter == '"' || letter == '\''):
			quote = letter
		case letter == quote:
			quote = 0
		case quote == 0:
			b.WriteByte(letter)
		}
	}
	return b.String()
}

func bracesHoldOption(word string) bool {
	if !bracesExpand(word) {
		return false
	}
	bare := inputQuotes.Replace(variable.ReplaceAllString(Written(word), ""))
	before, _, _ := strings.Cut(bare, "{")
	if before != "" {
		return before[0] == '-' && !strings.Contains(before, "=")
	}
	return slices.ContainsFunc(strings.FieldsFunc(bare, func(r rune) bool { return strings.ContainsRune("{,}", r) }), func(piece string) bool {
		return len(piece) > 1 && piece[0] == '-'
	})
}

func (t cloudTool) standsAlone(arg string) bool {
	text := opening(arg)
	if Unread(arg) && !oneWord(arg) {
		return false
	}
	if strings.Contains(text, "=") {
		return true
	}
	if len(text) > 2 && text[1] != '-' {
		return slices.Contains(t.values, text[:2]) || !Unread(arg) && !slices.ContainsFunc([]byte(text[1:]), func(letter byte) bool { return !slices.Contains(t.flags, "-"+string(letter)) })
	}
	return !Unread(arg) && slices.Contains(t.flags, arg)
}

func readable(word string) string {
	if Unread(word) {
		return word
	}
	return Written(word)
}

func (c cloudCall) op(at int) string {
	if at < len(c.ops) {
		return c.ops[at].text
	}
	return ""
}

func (c cloudCall) names(at int, words []string) bool {
	return c.certain(at) && slices.Contains(words, c.op(at))
}

func (c cloudCall) certain(at int) bool {
	return at < len(c.ops) && !slices.ContainsFunc(c.ops[:at+1], func(w cloudWord) bool { return !w.certain() })
}

func (c cloudCall) open() bool {
	return c.fed || c.dashed
}

func (c cloudCall) empty() bool {
	return len(c.ops) == 0 && !c.open()
}

func (c cloudCall) changesUnlessUnread() cloudVerdict {
	if len(c.ops) == 0 || c.open() && c.tool.groups && len(c.ops) < groupedVerb || !c.certain(0) || Unread(c.op(1)) {
		return cloudUnclear
	}
	return cloudChanges
}

func (c cloudCall) isOption(at int) bool {
	return at == 0 || !strings.HasPrefix(opening(c.args[at-1]), "-") || c.tool.attached || c.tool.standsAlone(c.args[at-1])
}

func (c cloudCall) asksHelp() bool {
	if !c.given(helpFlags...) || !c.tool.helps && !c.endsWithHelp() {
		return false
	}
	at := slices.IndexFunc(c.ops, func(w cloudWord) bool { return slices.Contains(c.tool.runsRest, w.text) })
	return at < 0 || at == len(c.ops)-1
}

func (c cloudCall) endsWithHelp() bool {
	last := len(c.args) - 1
	name, _, _ := strings.Cut(opening(c.args[last]), "=")
	return slices.Contains(helpFlags, name) && c.isOption(last)
}

func (c cloudCall) given(options ...string) bool {
	found := false
	for i, a := range c.args {
		name, value, attached := strings.Cut(opening(a), "=")
		switch {
		case !slices.Contains(options, name):
		case attached && !switchedOn(value):
			return false
		default:
			found = found || c.isOption(i)
		}
	}
	return found
}

func (c cloudCall) dryRun() bool {
	if len(c.ops) == 0 || slices.Contains(c.tool.runsRest, c.op(0)) {
		return false
	}
	cleared := false
	for i, a := range c.args {
		if name, value, _ := strings.Cut(opening(a), "="); name == "--dry-run" {
			cleared = slices.Contains(dryRunValues, value) && (cleared || c.isOption(i))
		}
	}
	return cleared
}

func judgeTerraform(c cloudCall) cloudVerdict {
	if c.empty() || c.certain(0) && !c.names(0, terraformChanges) {
		return cloudReads
	}
	return c.changesUnlessUnread()
}

func judgeKubectl(c cloudCall) cloudVerdict {
	if c.empty() || c.names(0, kubectlReads) || c.names(1, kubectlGroupReads[c.op(0)]) || c.dryRun() {
		return cloudReads
	}
	return c.changesUnlessUnread()
}

func judgeHelm(c cloudCall) cloudVerdict {
	switch {
	case c.names(0, helmPlugins):
		return c.addsOnUnless(helmPluginReads)
	case c.empty(), c.names(0, helmReads), c.dryRun():
		return cloudReads
	}
	return c.changesUnlessUnread()
}

func (c cloudCall) addsOnUnless(reads []string) cloudVerdict {
	if len(c.ops) == 1 && !c.open() || c.names(1, reads) {
		return cloudReads
	}
	return cloudAddsOn
}

func judgeGitHub(c cloudCall) cloudVerdict {
	group := c.op(0)
	own, known := ghGroups[group]
	switch {
	case c.names(0, []string{"api"}):
		return judgeGitHubAPI(c)
	case c.names(0, ghExtensions):
		return c.addsOnUnless(ghExtensionReads)
	case slices.Contains(ghCodespaces, group) && c.names(1, []string{"ports"}) && (len(c.ops) > groupedVerb || c.open()) && !c.names(2, []string{"forward"}):
		return c.changesUnlessUnread()
	case group == "issue" && c.names(1, []string{"develop"}) && c.given("-l", "--list"):
		return cloudReads
	case c.empty(), c.names(0, ghReads), c.names(1, ghListed[group]), group == "repo" && c.names(2, ghKept[c.op(1)]),
		group == "pr" && c.names(1, []string{"create"}) && c.dryRun(),
		known && c.certain(0) && (len(c.ops) == 1 && !c.open() || c.names(1, ghShared) || c.names(1, own)):
		return cloudReads
	}
	return c.changesUnlessUnread()
}

func judgeGitHubAPI(c cloudCall) cloudVerdict {
	read := ghAPI.arguments(c.args)
	switch endpoints := read.operands[1:]; {
	case c.dashed, read.has(optUnknown), len(endpoints) > 1 && slices.ContainsFunc(endpoints, Unread):
		return cloudUnclear
	case len(endpoints) > 0 && endpoints[0] == graphqlEndpoint:
		if graphqlReads(read) {
			return cloudReads
		}
	case slices.Contains(ghGets, method(read)), !read.has(optMethod) && !read.has(optField) && !read.has(optBody):
		return cloudReads
	}
	return cloudChanges
}

func method(read arguments) string {
	return strings.ToUpper(strings.TrimPrefix(read.last(optMethod), "="))
}

func graphqlReads(read arguments) bool {
	asked := false
	for _, option := range read.options {
		if option.kind == optBody {
			return false
		}
		if option.kind != optField {
			continue
		}
		name, query, named := strings.Cut(strings.TrimPrefix(opening(option.value), "="), "=")
		switch {
		case !named && Unread(option.value):
			return false
		case name != graphqlQuery:
			continue
		}
		text := strings.TrimSpace(query)
		if Unread(option.value) || strings.HasPrefix(text, "@") || strings.Contains(strings.ToLower(text), graphqlMutation) {
			return false
		}
		asked = true
	}
	return asked
}

func judgeAWS(c cloudCall) cloudVerdict {
	verb := c.op(1)
	switch first, _, _ := strings.Cut(verb, "-"); {
	case c.dashed, bracesExpand(c.op(0)):
		return cloudUnclear
	case len(c.ops) < groupedVerb && !c.fed:
		if len(c.ops) == 0 || c.certain(0) {
			return cloudReads
		}
	case len(c.ops) < groupedVerb, !c.ops[1].certain():
	case !c.certain(0) && slices.Contains(awsQuiet, first), c.certain(0) && !awsDeletes(c, verb):
		return cloudReads
	}
	return c.changesUnlessUnread()
}

func awsDeletes(c cloudCall, verb string) bool {
	if c.op(0) != "s3" {
		return deletesInCloud(verb, awsQuiet)
	}
	if c.given("--dryrun") {
		return false
	}
	switch verb {
	case "mv":
		return c.movesFrom(2, c.certain(1), "s3://")
	case "sync":
		return c.hasOption(func(name string) bool { return strings.HasPrefix(name, "--del") })
	}
	return deletesInCloud(verb, nil)
}

func (c cloudCall) movesFrom(at int, settled bool, scheme string) bool {
	return !settled || at >= len(c.ops) || !c.ops[at].certain() || strings.HasPrefix(c.op(at), scheme)
}

func (c cloudCall) hasOption(named func(name string) bool) bool {
	return slices.ContainsFunc(c.args, func(a string) bool {
		name, _, _ := strings.Cut(opening(a), "=")
		return named(name)
	})
}

func deleteOption(name string) bool {
	return strings.HasPrefix(name, deleteFlag+"-") || strings.HasPrefix(name, shortestDelete) && strings.HasPrefix(deleteFlag, name)
}

func deletesInCloud(verb string, quiet []string) bool {
	parts := strings.Split(verb, "-")
	return !slices.Contains(quiet, parts[0]) && (parts[0] == "release" || slices.ContainsFunc(parts, func(p string) bool { return slices.Contains(cloudDeletes, p) }))
}

func judgeAzure(c cloudCall) cloudVerdict {
	if !c.names(0, []string{"rest"}) {
		return judgeGrouped(c)
	}
	read := azRest.arguments(c.args)
	switch asked := method(read); {
	case c.open(), read.has(optUnknown), len(read.operands) > 1, Unread(asked):
		return cloudUnclear
	case asked == "DELETE":
		return cloudChanges
	}
	return cloudReads
}

func judgeGrouped(c cloudCall) cloudVerdict {
	known, unread, settled := len(c.ops) == 0 && !c.fed || c.names(0, groupFirstVerbs), false, true
	mayBeGroup := false
	for i, op := range c.ops {
		settled = settled && op.certain()
		if Unread(op.text) || !known && patternMayBeVerb(op.text) {
			unread = unread || !known && !isArgument(op.text)
			continue
		}
		word := strings.ToLower(op.text)
		first, _, _ := strings.Cut(word, "-")
		switch {
		case !unread && !op.doubtful && slices.Contains(groupQuiet, word):
			return cloudReads
		case word == "clear" && c.op(0) == "account" && i == 1 && len(c.ops) == 2 && settled:
			known = true
		case !known && deletesInCloud(word, groupQuiet), mayBeGroup && slices.Contains(cloudDeletes, word), word == "mv" && c.op(0) == "storage" && c.movesFrom(i+1, settled, "gs://"):
			return cloudChanges
		case op.doubtful, !slices.ContainsFunc(c.ops[:i], cloudWord.pastStage):
		case slices.Contains(groupVerbs, word), slices.Contains(groupVerbStarts, first):
			known = known || c.settles(i)
			mayBeGroup = mayBeGroup || c.tool.named && (slices.Contains(groupsLikeVerbs, word) || word == "set" && i > 0 && c.op(i-1) == "rewrite-rule")
		}
	}
	switch {
	case c.hasOption(deleteOption):
		return cloudChanges
	case unread, c.fed && !known, c.dashed && !slices.ContainsFunc(c.ops, func(w cloudWord) bool { return slices.Contains(groupRunsRest, w.text) }):
		return cloudUnclear
	}
	return cloudReads
}

func (c cloudCall) settles(at int) bool {
	return !c.tool.named || c.op(0) == registryGroup || c.op(0) == configGroup && at == 1 || !c.wordFollows(at)
}

func (c cloudCall) wordFollows(at int) bool {
	if at+1 < len(c.ops) {
		return !c.ops[at+1].doubtful
	}
	return c.fed && c.args[len(c.args)-1] == c.op(at)
}

func patternMayBeVerb(word string) bool {
	return strings.ContainsAny(word, GlobChars) && !strings.ContainsFunc(widened(word), func(r rune) bool { return inNoVerb(r) && !strings.ContainsRune(GlobChars, r) })
}

func isArgument(word string) bool {
	if bracesExpand(word) || !Unread(word) {
		return false
	}
	start, _, _ := strings.Cut(opening(word), "$")
	return !strings.ContainsAny(start, "`\"'\\(") && strings.ContainsFunc(start, inNoVerb) || oneWord(word) && strings.ContainsFunc(besidesVariables(Written(word)), inNoVerb)
}

func besidesVariables(quoted string) string {
	text := variable.ReplaceAllString(strings.ReplaceAll(quoted, `"`, ""), "")
	if strings.ContainsAny(text, "$`") {
		return ""
	}
	return text
}

func inNoVerb(r rune) bool {
	return r != '-' && !between('a', 'z')(r) && !between('0', '9')(r)
}
