package domain

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	gitConfigCount = "GIT_CONFIG_COUNT"
	gitConfigKey   = "GIT_CONFIG_KEY_"
	gitConfigValue = "GIT_CONFIG_VALUE_"
	gitNoLazyFetch = "GIT_NO_LAZY_FETCH=1"
)

var telemetryHeaderVars = []string{
	"OTEL_EXPORTER_OTLP_HEADERS",
	"OTEL_EXPORTER_OTLP_TRACES_HEADERS",
	"OTEL_EXPORTER_OTLP_METRICS_HEADERS",
	"OTEL_EXPORTER_OTLP_LOGS_HEADERS",
}

func CommandVariables() []string {
	return []string{"GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=false", "GIT_SEQUENCE_EDITOR=false", "AGENT=zest", "ZEST=1"}
}

var hardenedGitConfig = [][2]string{
	{"core.fsmonitor", "false"},
	{"core.hooksPath", "/dev/null"},
	{"safe.bareRepository", "explicit"},
}

func ChildEnv(environ []string, keyVars ...string) []string {
	set := CommandVariables()
	drop := map[string]bool{"BASH_ENV": true, "ENV": true}
	for _, kv := range set {
		drop[varName(kv)] = true
	}
	for _, v := range telemetryHeaderVars {
		drop[v] = true
	}
	for _, v := range keyVars {
		if v != "" {
			drop[v] = true
		}
	}
	env := make([]string, 0, len(environ)+len(set))
	for _, kv := range environ {
		name := varName(kv)
		if drop[name] || strings.HasPrefix(name, "ZEST_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, set...)
}

func HardenGit(env []string) ([]string, error) {
	first := 0
	for _, kv := range env {
		value, ok := strings.CutPrefix(kv, gitConfigCount+"=")
		if !ok {
			continue
		}
		n, err := configCount(value)
		if err != nil {
			return nil, err
		}
		first = n
	}
	set := []string{gitNoLazyFetch}
	for i, kv := range hardenedGitConfig {
		n := strconv.Itoa(first + i)
		set = append(set, gitConfigKey+n+"="+kv[0], gitConfigValue+n+"="+kv[1])
	}
	set = append(set, gitConfigCount+"="+strconv.Itoa(first+len(hardenedGitConfig)))
	replaced := make(map[string]bool, len(set))
	for _, kv := range set {
		replaced[varName(kv)] = true
	}
	out := make([]string, 0, len(env)+len(set))
	for _, kv := range env {
		if !replaced[varName(kv)] {
			out = append(out, kv)
		}
	}
	return append(out, set...), nil
}

func configCount(value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 || n > math.MaxInt32-len(hardenedGitConfig) || strings.TrimLeft(value, "0123456789") != "" {
		return 0, fmt.Errorf("%s in the environment is %q, which Zest can't read as a count of git settings, so it can't add its own after yours", gitConfigCount, value)
	}
	return n, nil
}

func varName(kv string) string {
	name, _, _ := strings.Cut(kv, "=")
	return name
}
