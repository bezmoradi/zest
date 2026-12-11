package domain

func FirstMessage(instructions, prompt string) string {
	if instructions == "" {
		return prompt
	}
	return instructions + "\n\n" + prompt
}
