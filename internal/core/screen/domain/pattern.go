package domain

import (
	"errors"
	"fmt"
	"slices"
)

type Kind string

const (
	Prompt     Kind = "prompt"
	PastPrompt Kind = "past-prompt"
	PromptNote Kind = "prompt-note"
	Done       Kind = "done"
	Note       Kind = "note"
	Result     Kind = "result"
	Output     Kind = "output"
	OwnOutput  Kind = "own-output"
	Answer     Kind = "answer"
	Heading    Kind = "heading"
	Paragraph  Kind = "paragraph"
	Bullet     Kind = "bullet"
	Numbered   Kind = "numbered"
	Quote      Kind = "quote"
	Break      Kind = "break"
	Strong     Kind = "strong"
	Emphasis   Kind = "emphasis"
	CodeWords  Kind = "code-words"
	Link       Kind = "link"
	CodeBlock  Kind = "code-block"
	Table      Kind = "table"
	Header     Kind = "header"
	Working    Kind = "working"
	Hint       Kind = "hint"
	Waiting    Kind = "waiting"
	ListRow    Kind = "list"
	ReportRow  Kind = "report"
)

type Slot string

const (
	Words   Slot = "words"
	Outcome Slot = "outcome"
	Earlier Slot = "earlier"
	Lines   Slot = "lines"
	Saved   Slot = "saved"
	Path    Slot = "path"
	Notes   Slot = "notes"
	Blocks  Slot = "blocks"
	Number  Slot = "number"
	Label   Slot = "label"
	Address Slot = "address"
	Head    Slot = "head"
	Cells   Slot = "cells"
	Product Slot = "product"
	Version Slot = "version"
	What    Slot = "what"
	Elapsed Slot = "elapsed"
	Keys    Slot = "keys"
	Rest    Slot = "rest"

	RowSelected Slot = "selected"
	RowName     Slot = "name"
	RowValue    Slot = "value"
	RowNote     Slot = "note"
	RowInUse    Slot = "in-use"
	RowTitle    Slot = "title"
)

type Piece struct {
	Mark   string
	Slot   Slot
	Role   Role
	Bold   bool
	Faint  bool
	Italic bool
}

type Row struct {
	Indent  int
	Pieces  []Piece
	EachRow bool
	Between Piece
}

type Pattern struct {
	Rows []Row
}

type Element struct {
	Kind    Kind
	Pattern Pattern
}

type Drawing struct {
	Marks    []Mark
	Elements []Element
}

const (
	mostIndent  = 8
	leastBeside = 2
)

type wanted struct {
	kind    Kind
	rows    [][]Slot
	bare    bool
	columns bool
	others  bool
	free    bool
}

func wantedElements() []wanted {
	words, blocks, line := [][]Slot{{Words}}, [][]Slot{{Blocks}}, [][]Slot{{}}
	return []wanted{
		{kind: Prompt, rows: words},
		{kind: PastPrompt, rows: words},
		{kind: PromptNote, rows: words},
		{kind: Done, rows: words},
		{kind: Note, rows: words},
		{kind: Result, rows: [][]Slot{{Outcome}}},
		{kind: Output, rows: [][]Slot{{Earlier}, {Lines}, {Saved, Path}}, others: true},
		{kind: OwnOutput, rows: [][]Slot{{Notes}, {Lines}}, others: true},
		{kind: Answer, rows: blocks, others: true},
		{kind: Heading, rows: words},
		{kind: Paragraph, rows: words},
		{kind: Bullet, rows: blocks},
		{kind: Numbered, rows: [][]Slot{{Number, Blocks}}, bare: true},
		{kind: Quote, rows: blocks},
		{kind: Break, rows: line},
		{kind: Strong, rows: words, bare: true},
		{kind: Emphasis, rows: words, bare: true},
		{kind: CodeWords, rows: words, bare: true},
		{kind: Link, rows: [][]Slot{{Label, Address}}, bare: true},
		{kind: CodeBlock, rows: [][]Slot{{Lines}}},
		{kind: Table, rows: [][]Slot{{Head}, {}, {Cells}}, bare: true, columns: true},
		{kind: Header, rows: [][]Slot{{Product, Version}}},
		{kind: Working, rows: [][]Slot{{What, Elapsed, Keys}}, bare: true, free: true},
		{kind: Hint, rows: words},
		{kind: Waiting, rows: [][]Slot{{Label, Words}, {Rest}}, free: true},
		{kind: ListRow, rows: [][]Slot{{RowSelected, RowName, RowValue, RowNote, RowInUse, RowTitle}}},
		{kind: ReportRow, rows: [][]Slot{{RowName, RowValue, RowNote, RowTitle}}, bare: true},
	}
}

func CheckDrawing(d Drawing) error {
	marks := map[string]bool{}
	for _, mark := range d.Marks {
		if err := checkMark(mark); err != nil {
			return fmt.Errorf("the mark %q: %w", mark.Name, err)
		}
		if marks[mark.Name] {
			return fmt.Errorf("the mark %q is there twice", mark.Name)
		}
		marks[mark.Name] = true
	}
	elements := slices.Clone(d.Elements)
	for _, want := range wantedElements() {
		at := slices.IndexFunc(elements, func(e Element) bool { return e.Kind == want.kind })
		if at < 0 {
			return fmt.Errorf("the pattern for %q is missing", want.kind)
		}
		if err := checkPattern(elements[at].Pattern, want, marks); err != nil {
			return fmt.Errorf("the pattern for %q: %w", want.kind, err)
		}
		elements = slices.Delete(elements, at, at+1)
	}
	if len(elements) > 0 {
		return fmt.Errorf("the pattern for %q is there twice, or nothing of that kind is drawn", elements[0].Kind)
	}
	return checkPlaces(d.Marks, d.Elements)
}

var errOnlyWarnings = fmt.Errorf("the role %q is only for warnings, which Zest draws itself", Warning)

func checkPattern(p Pattern, want wanted, marks map[string]bool) error {
	if len(p.Rows) != len(want.rows) {
		return fmt.Errorf("it has %d rows, and must have %d", len(p.Rows), len(want.rows))
	}
	for i, row := range p.Rows {
		if err := checkRow(row, want.rows[i], want.free, marks); err != nil {
			return fmt.Errorf("row %d: %w", i+1, err)
		}
		if want.bare && (row.Indent > 0 || row.EachRow || len(want.rows[i]) > 0 && row.Pieces[0].Mark != "") {
			return fmt.Errorf("row %d: a text inside a line, a number and a row of a table have no mark in front and no indent", i+1)
		}
		if want.others && row.Indent < leastBeside && row.Pieces[0].Mark == "" {
			return fmt.Errorf("row %d: without a mark in front or an indent of %d, others' words could pass for a line of Zest itself", i+1, leastBeside)
		}
		if err := checkBetween(row.Between, want.columns, marks); err != nil {
			return fmt.Errorf("row %d: %w", i+1, err)
		}
	}
	return nil
}

func checkIndent(by int) error {
	if by < 0 || by > mostIndent {
		return fmt.Errorf("an indent is 0 to %d, not %d", mostIndent, by)
	}
	return nil
}

func checkRow(r Row, want []Slot, free bool, marks map[string]bool) error {
	if err := checkIndent(r.Indent); err != nil {
		return err
	}
	var slots []Slot
	for i, piece := range r.Pieces {
		switch {
		case (piece.Mark == "") == (piece.Slot == ""):
			return errors.New("each piece is either a mark or a slot")
		case piece.Mark != "" && i > 0:
			return fmt.Errorf("the mark %q stands behind another piece, and a mark comes first", piece.Mark)
		case piece.Mark != "" && !marks[piece.Mark]:
			return fmt.Errorf("no mark is called %q", piece.Mark)
		case !knownRole(piece.Role):
			return errUnknownRole(piece.Role)
		case piece.Role == Warning:
			return errOnlyWarnings
		case piece.Slot != "":
			slots = append(slots, piece.Slot)
		}
	}
	if free {
		slices.Sort(slots)
		want = slices.Sorted(slices.Values(want))
	}
	if !slices.Equal(slots, want) {
		return fmt.Errorf("it has the slots %q, and must have %q, each once and in this order", slots, want)
	}
	if len(r.Pieces) == 0 {
		return errors.New("it has no slot, so it needs the mark that fills it")
	}
	return nil
}

func checkBetween(p Piece, columns bool, marks map[string]bool) error {
	switch {
	case !columns && p != Piece{}:
		return errors.New("only a table has something between its columns")
	case columns && (p.Slot != "" || !marks[p.Mark]):
		return errors.New("it needs a mark between its columns")
	case columns && !knownRole(p.Role):
		return errUnknownRole(p.Role)
	case columns && p.Role == Warning:
		return errOnlyWarnings
	}
	return nil
}
