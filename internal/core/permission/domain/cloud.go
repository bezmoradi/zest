package domain

import (
	"slices"
	"strings"
)

const (
	HoldTerraform    = autopilotAsks + "it changes or destroys infrastructure"
	HoldCluster      = autopilotAsks + "it can change a cluster"
	HoldGitHub       = autopilotAsks + "it can change something on GitHub"
	HoldCloudDelete  = autopilotAsks + "it deletes something in the cloud"
	graphqlEndpoint  = "graphql"
	graphqlMutation  = "mutation"
	graphqlQueryText = "query="
)

type cloudTool struct {
	hold   string
	values []string
	names  int
	looks  func(call cloudCall) bool
}

type cloudCall struct {
	args []string
	ops  []string
	fed  bool
}

var cloudTools = map[string]cloudTool{
	"terraform": {hold: HoldTerraform, looks: terraformLooks},
	"tofu":      {hold: HoldTerraform, looks: terraformLooks},
	"kubectl": {hold: HoldCluster, looks: kubectlLooks, values: []string{
		"-n", "--namespace", "--context", "--cluster", "--kubeconfig", "-s", "--server", "--user", "--username", "--password", "--token", "--as", "--as-group", "--as-uid",
		"--cache-dir", "--certificate-authority", "--client-certificate", "--client-key", "--request-timeout", "--tls-server-name", "--profile", "--profile-output", "-v", "--v", "--vmodule", "--kuberc",
	}},
	"helm": {hold: HoldCluster, looks: helmLooks, values: []string{
		"-n", "--namespace", "--kube-context", "--kubeconfig", "--kube-apiserver", "--kube-as-user", "--kube-as-group", "--kube-ca-file", "--kube-token", "--kube-tls-server-name",
		"--registry-config", "--repository-cache", "--repository-config", "--burst-limit", "--qps", "--content-cache", "--color", "--colour",
	}},
	"gh": {hold: HoldGitHub, names: 2, looks: ghLooks, values: []string{"-R", "--repo", "--hostname"}},
	"aws": {hold: HoldCloudDelete, names: 2, looks: awsLooks, values: []string{
		"--profile", "--region", "--output", "--endpoint-url", "--query", "--color", "--ca-bundle", "--cli-read-timeout", "--cli-connect-timeout", "--cli-binary-format",
	}},
	"gcloud": {hold: HoldCloudDelete, looks: groupedLooks, values: []string{
		"--project", "--account", "--billing-project", "--configuration", "--flags-file", "--format", "--filter", "--impersonate-service-account", "--access-token-file", "--verbosity", "--trace-token",
		"--region", "--zone", "--location",
	}},
	"az": {hold: HoldCloudDelete, looks: groupedLooks, values: []string{"--subscription", "-o", "--output", "--query", "-n", "--name", "-g", "--resource-group"}},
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
		"dependency", "dep", "dependencies", "package", "create", "pull", "fetch", "repo", "plugin", "registry",
	}
	dryRuns  = []string{"--dry-run", "--dry-run=client", "--dry-run=server", "--dry-run=true"}
	ghReads  = []string{"status", "version", "help", "browse", "search", "auth", "config", "alias", "completion", "extension", "extensions", "ext"}
	ghShared = []string{"list", "ls", "view", "status", "diff", "checks", "watch", "download", "clone", "checkout", "co", "verify", "verify-asset"}
	ghGroups = map[string][]string{
		"pr": nil, "issue": nil, "repo": {"set-default", "gitignore", "license"}, "run": nil, "release": nil, "gist": nil, "workflow": nil, "cache": nil, "secret": nil, "variable": {"get"},
		"ruleset": {"check"}, "rs": {"check"}, "org": nil, "project": {"field-list", "item-list"}, "ssh-key": nil, "gpg-key": nil, "attestation": {"trusted-root"}, "at": {"trusted-root"},
		"codespace": {"ports", "logs"}, "cs": {"ports", "logs"},
	}
	ghClones     = []string{"label"}
	ghSends      = []string{"-f", "-F", "--field", "--raw-field", "--input"}
	ghGets       = []string{"GET", "HEAD"}
	awsQuiet     = []string{"describe", "get", "list", "head", "wait", "cancel", "search", "test", "validate"}
	cloudDeletes = []string{"delete", "deletion", "terminate", "remove", "deregister", "purge", "destroy", "rm", "rb"}
	groupQuiet   = []string{"describe", "list", "show", "help"}
)

func cloudHold(name string, call Call) string {
	tool, ok := cloudTools[name]
	if !ok {
		return ""
	}
	args := beforeDashes(call.Words[1:])
	seen := cloudCall{args: args, ops: operandsAfter(args, tool.values), fed: call.Args.Kind != InputNone}
	switch {
	case len(args) > 0 && slices.Contains(helpFlags, args[len(args)-1]), tool.looks(seen):
		return ""
	case len(seen.ops) == 0 || seen.fed && len(seen.ops) < tool.names || slices.ContainsFunc(seen.ops[:min(len(seen.ops), 2)], Unread):
		return HoldOn(HoldUnreadCommand, shown(call.Words))
	}
	return HoldOn(tool.hold, shown(call.Words))
}

func beforeDashes(args []string) []string {
	if at := slices.Index(args, "--"); at >= 0 {
		return args[:at]
	}
	return args
}

func operandsAfter(args, values []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case Unread(a) || len(a) < 2 || a[0] != '-':
			out = append(out, readable(a))
		case slices.Contains(values, a):
			i++
		}
	}
	return out
}

func readable(word string) string {
	if Unread(word) {
		return word
	}
	return Written(word)
}

func (c cloudCall) op(at int) string {
	if at < len(c.ops) {
		return c.ops[at]
	}
	return ""
}

func (c cloudCall) names(at int, words []string) bool {
	return slices.Contains(words, c.op(at))
}

func (c cloudCall) has(words []string) bool {
	return slices.ContainsFunc(c.args, func(a string) bool { return slices.Contains(words, a) })
}

func (c cloudCall) empty() bool {
	return len(c.ops) == 0 && !c.fed
}

func terraformLooks(c cloudCall) bool {
	return c.empty() || c.op(0) != "" && !Unread(c.op(0)) && !c.names(0, terraformChanges)
}

func kubectlLooks(c cloudCall) bool {
	return c.empty() || c.names(0, kubectlReads) || c.names(1, kubectlGroupReads[c.op(0)]) || c.has(dryRuns)
}

func helmLooks(c cloudCall) bool {
	return c.empty() || c.names(0, helmReads) || c.has(dryRuns)
}

func ghLooks(c cloudCall) bool {
	group := c.op(0)
	if group == "api" {
		return ghAPIReads(c)
	}
	if c.empty() || slices.Contains(ghReads, group) || slices.Contains(ghClones, group) && c.op(1) == "list" {
		return true
	}
	if group == "pr" && c.op(1) == "create" && c.has(dryRuns) {
		return true
	}
	own, known := ghGroups[group]
	return known && (len(c.ops) == 1 && !c.fed || c.names(1, ghShared) || c.names(1, own))
}

func ghAPIReads(c cloudCall) bool {
	method, sends := "", false
	for i, a := range c.args {
		switch {
		case Unread(a) && strings.HasPrefix(Written(a), "-"):
			return false
		case a == "-X" || a == "--method":
			method = "?"
			if i+1 < len(c.args) {
				method = strings.ToUpper(c.args[i+1])
			}
		case strings.HasPrefix(a, "-X"):
			method = strings.ToUpper(strings.TrimPrefix(strings.TrimPrefix(a, "-X"), "="))
		case strings.HasPrefix(a, "--method="):
			method = strings.ToUpper(strings.TrimPrefix(a, "--method="))
		case sendsField(a):
			sends = true
		}
	}
	if slices.Contains(c.ops, graphqlEndpoint) {
		return graphqlReads(c.args)
	}
	return slices.Contains(ghGets, method) || method == "" && !sends
}

func sendsField(a string) bool {
	name, _, _ := strings.Cut(a, "=")
	return slices.Contains(ghSends, name) || len(a) > 2 && slices.Contains(ghSends, a[:2]) && a[1] != '-'
}

func graphqlReads(args []string) bool {
	asked := false
	for _, a := range args {
		_, query, asks := strings.Cut(a, graphqlQueryText)
		if !asks {
			if strings.HasPrefix(a, "--input") {
				return false
			}
			continue
		}
		text := strings.TrimSpace(query)
		if Unread(a) || strings.HasPrefix(text, "@") || strings.Contains(strings.ToLower(text), graphqlMutation) {
			return false
		}
		asked = true
	}
	return asked
}

func awsLooks(c cloudCall) bool {
	verb := c.op(1)
	switch {
	case len(c.ops) < 2 && !c.fed:
		return true
	case verb == "" || Unread(verb):
		return false
	case c.op(0) != "s3":
		return !deletesInCloud(verb, awsQuiet)
	case c.has([]string{"--dryrun"}):
		return true
	case verb == "mv":
		return !strings.HasPrefix(c.op(2), "s3://") && !Unread(c.op(2))
	case verb == "sync":
		return !c.has([]string{"--delete"})
	}
	return !deletesInCloud(verb, nil)
}

func deletesInCloud(verb string, quiet []string) bool {
	parts := strings.Split(verb, "-")
	return !slices.Contains(quiet, parts[0]) && (parts[0] == "release" || slices.ContainsFunc(parts, func(p string) bool { return slices.Contains(cloudDeletes, p) }))
}

func groupedLooks(c cloudCall) bool {
	if len(c.ops) == 0 {
		return !c.fed
	}
	if Unread(c.ops[0]) {
		return false
	}
	for _, op := range c.ops {
		first, _, _ := strings.Cut(op, "-")
		switch {
		case slices.Contains(groupQuiet, op):
			return true
		case Unread(op):
			continue
		case slices.Contains(cloudDeletes, first):
			return false
		}
	}
	return !slices.ContainsFunc(c.args, func(a string) bool { return strings.HasPrefix(a, "--delete-") })
}
