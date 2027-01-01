package domain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

type TextStyle struct {
	Text   string
	Role   *Role
	Bold   *bool
	Italic *bool
	Faint  *bool
	Indent *int
}

type Order struct {
	Line  string
	Texts []string
}

type styledText struct {
	name    string
	kind    Kind
	slot    Slot
	indents bool
	marked  bool
}

func answerTexts() []styledText {
	return []styledText{
		{name: "heading", kind: Heading, slot: Words, indents: true},
		{name: "paragraph", kind: Paragraph, slot: Words, indents: true},
		{name: "bullet", kind: Bullet, indents: true},
		{name: "number", kind: Numbered, slot: Number},
		{name: "quote", kind: Quote, indents: true},
		{name: "break", kind: Break, indents: true},
		{name: "strong", kind: Strong, slot: Words},
		{name: "emphasis", kind: Emphasis, slot: Words},
		{name: "code", kind: CodeWords, slot: Words},
		{name: "code-block", kind: CodeBlock, slot: Lines, indents: true},
		{name: "link", kind: Link, slot: Label},
		{name: "address", kind: Link, slot: Address},
		{name: "table-head", kind: Table, slot: Head},
		{name: "table", kind: Table, slot: Cells},
		{name: "table-lines", kind: Table},
	}
}

func screenTexts() []styledText {
	return []styledText{
		{name: "product", kind: Header, slot: Product},
		{name: "version", kind: Header, slot: Version},
		{name: "work", kind: Working, slot: What},
		{name: "work-time", kind: Working, slot: Elapsed},
		{name: "work-keys", kind: Working, slot: Keys},
		{name: "hint", kind: Hint, slot: Words},
		{name: "waiting-label", kind: Waiting, slot: Label},
		{name: "waiting", kind: Waiting, slot: Words},
		{name: "waiting-more", kind: Waiting, slot: Rest},
		{name: "list-title", kind: ListRow, slot: RowTitle},
		{name: "list-name", kind: ListRow, slot: RowName},
		{name: "list-value", kind: ListRow, slot: RowValue},
		{name: "list-note", kind: ListRow, slot: RowNote},
		{name: "list-in-use", kind: ListRow, slot: RowInUse},
		{name: "list-selected", kind: ListRow, slot: RowSelected, marked: true},
		{name: "report-title", kind: ReportRow, slot: RowTitle},
		{name: "report-name", kind: ReportRow, slot: RowName},
		{name: "report-value", kind: ReportRow, slot: RowValue},
		{name: "report-note", kind: ReportRow, slot: RowNote},
	}
}

func orderedLines() []Order {
	return []Order{
		{Line: "work", Texts: []string{"work", "work-time", "work-keys"}},
		{Line: "waiting", Texts: []string{"waiting-label", "waiting"}},
	}
}

type Changed struct {
	Marks   []Mark
	Answers []TextStyle
	Texts   []TextStyle
	Orders  []Order
}

func Restyle(standard Drawing, changed Changed) (Drawing, error) {
	drawing := copied(standard)
	for _, mark := range changed.Marks {
		if err := takeMark(drawing, mark); err != nil {
			return Drawing{}, fmt.Errorf("marks.%s: %w", mark.Name, err)
		}
	}
	if err := checkPlaces(drawing.Marks, drawing.Elements); err != nil {
		return Drawing{}, err
	}
	for _, style := range changed.Answers {
		if err := takeStyle(drawing, style, answerTexts(), "text of an answer"); err != nil {
			return Drawing{}, fmt.Errorf("answers.%s%w", style.Text, err)
		}
	}
	for _, style := range changed.Texts {
		if err := takeStyle(drawing, style, screenTexts(), "text of the screen"); err != nil {
			return Drawing{}, fmt.Errorf("texts.%s%w", style.Text, err)
		}
	}
	for _, order := range changed.Orders {
		if err := takeOrder(drawing, order); err != nil {
			return Drawing{}, fmt.Errorf("order.%s: %w", order.Line, err)
		}
	}
	return drawing, CheckDrawing(drawing)
}

func copied(d Drawing) Drawing {
	d.Marks, d.Elements = slices.Clone(d.Marks), slices.Clone(d.Elements)
	for i := range d.Elements {
		rows := slices.Clone(d.Elements[i].Pattern.Rows)
		for j := range rows {
			rows[j].Pieces = slices.Clone(rows[j].Pieces)
		}
		d.Elements[i].Pattern.Rows = rows
	}
	return d
}

func takeMark(d Drawing, mark Mark) error {
	at := slices.IndexFunc(d.Marks, func(m Mark) bool { return m.Name == mark.Name })
	if at < 0 {
		names := make([]string, 0, len(d.Marks))
		for _, m := range d.Marks {
			names = append(names, m.Name)
		}
		return fmt.Errorf("no mark is called %q; the marks are %s", mark.Name, listed(names))
	}
	if err := checkMark(mark); err != nil {
		return err
	}
	d.Marks[at] = mark
	return nil
}

func takeStyle(d Drawing, style TextStyle, texts []styledText, what string) error {
	at := slices.IndexFunc(texts, func(t styledText) bool { return t.name == style.Text })
	if at < 0 {
		names := make([]string, 0, len(texts))
		for _, t := range texts {
			names = append(names, t.name)
		}
		return fmt.Errorf(": no %s is called %q; the texts are %s", what, style.Text, listed(names))
	}
	text := texts[at]
	switch {
	case style.Role != nil && *style.Role == Warning:
		return fmt.Errorf(".role: %w", errOnlyWarnings)
	case style.Role != nil && !knownRole(*style.Role):
		return fmt.Errorf(".role: %w", errUnknownRole(*style.Role))
	case style.Indent != nil && !text.indents:
		return fmt.Errorf(".indent: %q stands inside a line, so it has no indent", text.name)
	case style.Indent != nil:
		if err := checkIndent(*style.Indent); err != nil {
			return fmt.Errorf(".indent: %w", err)
		}
	}
	element := slices.IndexFunc(d.Elements, func(e Element) bool { return e.Kind == text.kind })
	for i := range d.Elements[element].Pattern.Rows {
		row := &d.Elements[element].Pattern.Rows[i]
		if style.Indent != nil {
			row.Indent = *style.Indent
		}
		for j := range row.Pieces {
			if row.Pieces[j].Slot == text.slot || text.marked && row.Pieces[j].Mark != "" {
				style.change(&row.Pieces[j])
			}
		}
		if text.slot == "" && row.Between.Mark != "" {
			style.change(&row.Between)
		}
	}
	return nil
}

func (s TextStyle) change(piece *Piece) {
	if s.Role != nil {
		piece.Role = *s.Role
	}
	for _, given := range []struct {
		value *bool
		into  *bool
	}{{s.Bold, &piece.Bold}, {s.Italic, &piece.Italic}, {s.Faint, &piece.Faint}} {
		if given.value != nil {
			*given.into = *given.value
		}
	}
}

func listed[Name ~string](names []Name) string {
	texts := make([]string, 0, len(names))
	for _, name := range names {
		texts = append(texts, string(name))
	}
	return strings.Join(texts, ", ")
}

func takeOrder(d Drawing, order Order) error {
	lines := orderedLines()
	at := slices.IndexFunc(lines, func(o Order) bool { return o.Line == order.Line })
	if at < 0 {
		names := make([]string, 0, len(lines))
		for _, line := range lines {
			names = append(names, line.Line)
		}
		return fmt.Errorf("no line is called %q; the lines are %s", order.Line, listed(names))
	}
	names := lines[at].Texts
	if !slices.Equal(slices.Sorted(slices.Values(order.Texts)), slices.Sorted(slices.Values(names))) {
		return fmt.Errorf("it must name each of %s once", listed(names))
	}
	texts := screenTexts()
	ranks := map[Slot]int{}
	var kind Kind
	for rank, name := range order.Texts {
		text := texts[slices.IndexFunc(texts, func(t styledText) bool { return t.name == name })]
		ranks[text.slot], kind = rank, text.kind
	}
	element := slices.IndexFunc(d.Elements, func(e Element) bool { return e.Kind == kind })
	slices.SortStableFunc(d.Elements[element].Pattern.Rows[0].Pieces, func(a, b Piece) int { return cmp.Compare(ranks[a.Slot], ranks[b.Slot]) })
	return nil
}
