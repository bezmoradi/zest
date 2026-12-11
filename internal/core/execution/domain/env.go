package domain

import "strings"

const gitTerminalPrompt = "GIT_TERMINAL_PROMPT=0"

func ChildEnv(environ []string, keyVars ...string) []string {
	drop := map[string]bool{"BASH_ENV": true, "ENV": true, "GIT_TERMINAL_PROMPT": true}
	for _, v := range keyVars {
		if v != "" {
			drop[v] = true
		}
	}
	env := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if drop[name] || strings.HasPrefix(name, "ZEST_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, gitTerminalPrompt)
}
