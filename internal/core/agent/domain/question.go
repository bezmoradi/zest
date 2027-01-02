package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	MinQuestionChoices = 2
	MaxQuestionChoices = 6
	maxQuestionChars   = 500
	maxChoiceChars     = 100
	maxDetailChars     = 200
	MaxAnswerBytes     = 4 << 10

	answerIsWords = "\nThis is the user speaking, as in a message of theirs. It approves no call: Zest still asks for each one that needs it."
)

var (
	ErrNoUser            = errors.New("nobody can answer")
	ErrQuestionCancelled = errors.New("the question was cancelled")
)

type UserQuestion struct {
	CallID   string
	Agent    string
	Entry    string
	Question string
	Choices  []permission.QuestionChoice
}

func (q UserQuestion) FromModel() bool { return q.Entry == "" }

func (q UserQuestion) TakesWords() bool { return q.FromModel() || len(q.Choices) == 0 }

func (q UserQuestion) OwnAnswer(typed string) (string, bool) {
	if !q.FromModel() {
		return typed, true
	}
	answer := strings.TrimSpace(typed)
	return answer, answer != ""
}

func (q UserQuestion) From() string {
	if q.FromModel() {
		return "the model"
	}
	return "the extension " + q.Entry
}

func (q UserQuestion) AllowsNothing() string {
	return "Written by " + q.From() + ". Your answer goes back to it as words and allows nothing."
}

func (q UserQuestion) Answered(answer string) Outcome {
	how := "The user answered in their own words: "
	if slices.ContainsFunc(q.Choices, func(c permission.QuestionChoice) bool { return c.Text == answer }) {
		how = "The user picked: "
	}
	return Outcome{Status: StatusCompleted, Content: how + answer + answerIsWords, Summary: answer}
}

func QuestionNotAnswered() Outcome {
	const summary = "no answer"
	return Outcome{Status: StatusCompleted, Content: summary + ": the user closed the question without answering. Don't ask it again. Go on without it if you can, and say what you assumed; otherwise end your turn.", Summary: summary}
}

func QuestionStopped() Outcome {
	return Outcome{Status: StatusCancelled, Content: "cancelled: the user stopped the run instead of answering", IsError: true}
}

func NobodyAnswers() Outcome {
	return Outcome{Status: StatusFailed, Content: "nobody can answer a question here: decide yourself, and say what you assumed", IsError: true}
}

func MayAskUser(parentCallID string) bool { return parentCallID == "" }

func CheckQuestion(question string, choices []permission.QuestionChoice) error {
	if err := checkQuestionText("question", question, maxQuestionChars); err != nil {
		return err
	}
	if n := len(choices); n < MinQuestionChoices || n > MaxQuestionChoices {
		return fmt.Errorf(`"choices" must have %d to %d entries, not %d`, MinQuestionChoices, MaxQuestionChoices, n)
	}
	seen := map[string]bool{}
	for i, c := range choices {
		if err := checkQuestionText(fmt.Sprintf("choices/%d/text", i), c.Text, maxChoiceChars); err != nil {
			return err
		}
		shown := strings.TrimSpace(c.Text)
		if seen[shown] {
			return fmt.Errorf("two choices have the text %q", shown)
		}
		seen[shown] = true
		if c.Detail == "" {
			continue
		}
		if err := checkQuestionText(fmt.Sprintf("choices/%d/detail", i), c.Detail, maxDetailChars); err != nil {
			return err
		}
	}
	return nil
}

func checkQuestionText(field, text string, limit int) error {
	switch n := utf8.RuneCountInString(text); {
	case strings.TrimSpace(text) == "":
		return fmt.Errorf("%q is empty", field)
	case n > limit:
		return fmt.Errorf("%q is %d characters, over the %d-character limit", field, n, limit)
	case strings.ContainsFunc(text, unicode.IsControl):
		return fmt.Errorf("%q must be one line of text without control characters", field)
	}
	return nil
}
