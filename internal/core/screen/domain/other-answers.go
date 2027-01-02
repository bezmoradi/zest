package domain

import (
	"fmt"
	"slices"
)

type LookQuestion struct {
	Session  string
	Root     string
	ReadOnly bool
	Light    bool
}

type AnswerLook struct {
	Marks    []Mark
	Elements []Element
}

type LookReply struct {
	Look        AnswerLook
	NetworkUses int
}

func answerKinds() []Kind {
	var kinds []Kind
	for _, text := range answerTexts() {
		if !slices.Contains(kinds, text.kind) {
			kinds = append(kinds, text.kind)
		}
	}
	return kinds
}

func CheckAnswerLook(standard Drawing, look AnswerLook) error {
	for at, element := range look.Elements {
		if !slices.Contains(answerKinds(), element.Kind) {
			return fmt.Errorf("no element of an answer is called %q; the elements are %s", element.Kind, listed(answerKinds()))
		}
		if slices.ContainsFunc(look.Elements[:at], func(e Element) bool { return e.Kind == element.Kind }) {
			return fmt.Errorf("the pattern for %q is there twice", element.Kind)
		}
	}
	for _, mark := range look.Marks {
		if mark.Text == "" {
			return fmt.Errorf("the ascii sign %q stands in for no mark: a piece with ascii needs a mark too", mark.ASCII)
		}
	}
	return CheckDrawing(withLook(standard, look))
}

func RestyleOver(standard Drawing, look AnswerLook, changed Changed) (Drawing, error) {
	chosen := changed.answerKinds(standard)
	look.Elements = slices.DeleteFunc(slices.Clone(look.Elements), func(e Element) bool { return slices.Contains(chosen, e.Kind) })
	return Restyle(withLook(standard, look), changed)
}

func withLook(standard Drawing, look AnswerLook) Drawing {
	drawing := copied(standard)
	drawing.Marks = append(drawing.Marks, look.Marks...)
	for _, element := range look.Elements {
		at := slices.IndexFunc(drawing.Elements, func(e Element) bool { return e.Kind == element.Kind })
		drawing.Elements[at] = element
	}
	return drawing
}

func (c Changed) answerKinds(standard Drawing) []Kind {
	var chosen []Kind
	for _, text := range answerTexts() {
		if slices.ContainsFunc(c.Answers, func(s TextStyle) bool { return s.Text == text.name }) {
			chosen = append(chosen, text.kind)
		}
	}
	for _, element := range standard.Elements {
		if slices.ContainsFunc(c.Marks, func(m Mark) bool { return slices.Contains(marksOf(element), m.Name) }) {
			chosen = append(chosen, element.Kind)
		}
	}
	return chosen
}
