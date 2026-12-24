package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

var pullRequestEvents = []string{"pull_request", "pull_request_target", "pull_request_review"}

var needsSucceeded = regexp.MustCompile(`^!cancelled\(\)(?: && needs\.[\w-]+\.result == 'success')+$`)

type names []string

func (n *names) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*n = names{node.Value}
		return nil
	}
	return node.Decode((*[]string)(n))
}

type events map[string]yaml.Node

func (e *events) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		return node.Decode((*map[string]yaml.Node)(e))
	}
	var list names
	if err := node.Decode(&list); err != nil {
		return err
	}
	*e = events{}
	for _, name := range list {
		(*e)[name] = yaml.Node{}
	}
	return nil
}

type job struct {
	Name     string    `yaml:"name"`
	If       string    `yaml:"if"`
	Needs    names     `yaml:"needs"`
	Uses     string    `yaml:"uses"`
	Strategy yaml.Node `yaml:"strategy"`
}

type workflow struct {
	On   events          `yaml:"on"`
	Jobs map[string]*job `yaml:"jobs"`
}

func (w workflow) runsOnPullRequests() bool {
	return slices.ContainsFunc(pullRequestEvents, func(event string) bool {
		_, ok := w.On[event]
		return ok
	})
}

func (w workflow) filteredByPath() bool {
	return slices.ContainsFunc(pullRequestEvents, func(event string) bool {
		return slices.ContainsFunc(w.On[event].Content, func(setting *yaml.Node) bool {
			return setting.Value == "paths" || setting.Value == "paths-ignore"
		})
	})
}

func (w workflow) judged(id string, required map[string]bool) bool {
	for _, judge := range w.Jobs {
		if required[judge.Name] && judge.condition() == "always()" && slices.Contains(judge.Needs, id) {
			return true
		}
	}
	return false
}

func (j job) condition() string {
	text := strings.TrimSpace(j.If)
	if inner, ok := strings.CutPrefix(text, "${{"); ok {
		text = strings.TrimSuffix(inner, "}}")
	}
	return strings.Join(strings.Fields(text), " ")
}

func checkRequired(root string) ([]string, error) {
	const rulesetFile = ".github/rulesets/main.json"
	required, err := requiredNames(filepath.Join(root, rulesetFile))
	if err != nil {
		return nil, err
	}
	workflows, err := readWorkflows(root)
	if err != nil {
		return nil, err
	}
	var problems []string
	report := func(where, format string, args ...any) {
		problems = append(problems, where+": "+fmt.Sprintf(format, args...))
	}
	reporters := map[string][]string{}
	for file, w := range workflows {
		if !w.runsOnPullRequests() {
			continue
		}
		for id, j := range w.Jobs {
			where := file + ": job " + id
			reporters[j.Name] = append(reporters[j.Name], where)
			if j.Uses != "" || !j.Strategy.IsZero() || strings.Contains(j.Name, "${{") {
				report(where, "its name on a pull request can't be told from the file, so nothing shows that the ruleset requires it; give it a fixed name, without a matrix or a called workflow")
				continue
			}
			if !required[j.Name] {
				if !w.judged(id, required) {
					report(where, "a pull request can be merged while %q fails: add it to %s, or to the needs of a required job with if: always()", j.Name, rulesetFile)
				}
				continue
			}
			if w.filteredByPath() {
				report(where, "%q is required, but its workflow has a path filter, so a pull request it leaves out waits for it forever", j.Name)
			}
			condition := j.condition()
			if condition == "always()" {
				continue
			}
			if condition != "" && !needsSucceeded.MatchString(condition) {
				report(where, "%q is required and its if can skip it, and GitHub counts a skipped job as passed; drop the if, or use always()", j.Name)
				continue
			}
			for _, need := range j.Needs {
				if !w.judged(need, required) {
					report(where, "%q is skipped, which GitHub counts as passed, when job %s fails, and no required job with if: always() needs %s", j.Name, need, need)
				}
			}
		}
	}
	for name := range required {
		if len(reporters[name]) == 0 {
			report(rulesetFile, "it requires %q, which no job that runs on pull requests reports, so every merge would wait forever", name)
		}
	}
	for name, jobs := range reporters {
		if len(jobs) > 1 {
			sort.Strings(jobs)
			report(strings.Join(jobs, " and "), "they all report %q, so one can hide the other's failure", name)
		}
	}
	sort.Strings(problems)
	return problems, nil
}

func requiredNames(path string) (map[string]bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the ruleset: %w", err)
	}
	var ruleset struct {
		Rules []struct {
			Parameters struct {
				Checks []struct {
					Context string `json:"context"`
				} `json:"required_status_checks"`
			} `json:"parameters"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(data, &ruleset); err != nil {
		return nil, fmt.Errorf("read the ruleset %s: %w", path, err)
	}
	required := map[string]bool{}
	for _, rule := range ruleset.Rules {
		for _, check := range rule.Parameters.Checks {
			required[check.Context] = true
		}
	}
	if len(required) == 0 {
		return nil, fmt.Errorf("the ruleset %s requires no check", path)
	}
	return required, nil
}

func readWorkflows(root string) (map[string]workflow, error) {
	files, err := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.y*ml"))
	if err != nil {
		return nil, fmt.Errorf("list the workflows: %w", err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s has no workflows", root)
	}
	workflows := map[string]workflow{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("read a workflow: %w", err)
		}
		var w workflow
		if err := yaml.Unmarshal(data, &w); err != nil {
			return nil, fmt.Errorf("read the workflow %s: %w", file, err)
		}
		if len(w.On) == 0 || len(w.Jobs) == 0 {
			return nil, fmt.Errorf("the workflow %s has no events or no jobs", file)
		}
		for id, j := range w.Jobs {
			if j == nil {
				return nil, fmt.Errorf("the workflow %s has an empty job %s", file, id)
			}
			if j.Name == "" {
				j.Name = id
			}
		}
		relative, err := filepath.Rel(root, file)
		if err != nil {
			return nil, fmt.Errorf("name the workflow %s: %w", file, err)
		}
		workflows[relative] = w
	}
	return workflows, nil
}
