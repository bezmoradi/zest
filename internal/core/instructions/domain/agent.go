package domain

import (
	"path/filepath"
	"slices"
)

const (
	AgentFileEnd   = ".md"
	MaxAgentBytes  = 256 * 1024
	MaxAgents      = MaxSkills
	agentsListName = "agents"
)

var unusedAgentKeys = []string{"model", "tools"}

type Agent struct {
	Name        string
	Description string
	Scope       SkillScope
	Found       string
	Real        string
	Shadows     bool
}

func (a Agent) Listing() Listing {
	return Listing{Name: a.Name, Scope: a.Scope, Found: a.Found}
}

func (a Agent) Shadowing() Agent {
	a.Shadows = true
	return a
}

type AgentFile struct {
	Found string
	Real  string
}

type AgentScan struct {
	Files   []AgentFile
	Skipped []SkippedFolder
	Stopped bool
}

type AgentText struct {
	Agent  Agent
	Body   string
	Unused []string
}

func AgentsFolder(base string) string {
	return filepath.Join(base, agentsFolderName, agentsListName)
}

func (f Frontmatter) UnusedByAgent() []string {
	return slices.DeleteFunc(slices.Clone(unusedAgentKeys), func(key string) bool { return !slices.Contains(f.Keys, key) })
}
