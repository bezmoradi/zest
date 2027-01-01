package domain

const (
	maxInputShown  = 10_000
	inputTailShown = 2_000
)

type CommandInput struct {
	Text   string
	Hidden string
	Head   string
	Tail   string
	left   int
}

func NewCommandInput(text, hidden string) CommandInput {
	in := CommandInput{Text: text, Hidden: hidden, Head: hidden}
	runes := []rune(hidden)
	if left := len(runes) - maxInputShown; left > 0 {
		in.Head, in.Tail, in.left = string(runes[:maxInputShown-inputTailShown]), string(runes[len(runes)-inputTailShown:]), left
	}
	return in
}

func (c CommandInput) Given() bool {
	return c.Text != ""
}

func (c CommandInput) NotShown() string {
	if c.left == 0 {
		return ""
	}
	return NotShownMark + " " + GroupDigits(c.left) + " characters here aren't shown"
}
