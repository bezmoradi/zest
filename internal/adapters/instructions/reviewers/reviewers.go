package reviewers

type Prompt struct {
	Name string
	Text string
}

func Prompts() []Prompt {
	return []Prompt{
		{Name: "adjudicator", Text: adjudicatorPrompt},
		{Name: "adversarial", Text: adversarialPrompt},
		{Name: "architecture", Text: architecturePrompt},
		{Name: "css", Text: cssPrompt},
		{Name: "database", Text: databasePrompt},
		{Name: "design-pattern", Text: designPatternPrompt},
		{Name: "docker", Text: dockerPrompt},
		{Name: "go", Text: goPrompt},
		{Name: "kubernetes", Text: kubernetesPrompt},
		{Name: "opentelemetry", Text: opentelemetryPrompt},
		{Name: "python", Text: pythonPrompt},
		{Name: "react", Text: reactPrompt},
		{Name: "security", Text: securityPrompt},
		{Name: "slop", Text: slopPrompt},
		{Name: "terraform", Text: terraformPrompt},
		{Name: "typescript", Text: typescriptPrompt},
		{Name: "ui", Text: uiPrompt},
		{Name: "web-components", Text: webComponentsPrompt},
	}
}
