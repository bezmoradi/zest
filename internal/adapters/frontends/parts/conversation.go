package parts

import screen "github.com/bezmoradi/zest/internal/core/screen/domain"

const (
	indent       = 2
	outputIndent = 2 * indent
)

func Conversation() screen.Drawing {
	return screen.Drawing{Marks: marks(), Elements: []screen.Element{
		{Kind: screen.Prompt, Pattern: oneRow(0, mark(promptMark, screen.FromUser), screen.Piece{Slot: screen.Words, Role: screen.Plain, Bold: true})},
		{Kind: screen.PastPrompt, Pattern: oneRow(0, mark(promptMark, screen.FromUser), slot(screen.Words, screen.Muted))},
		{Kind: screen.PromptNote, Pattern: oneRow(indent, slot(screen.Words, screen.Muted))},
		{Kind: screen.Done, Pattern: oneRow(0, mark(doneMark, screen.Good), slot(screen.Words, screen.Plain))},
		{Kind: screen.Note, Pattern: oneRow(indent, slot(screen.Words, screen.Plain))},
		{Kind: screen.Result, Pattern: oneRow(indent, quietMark(resultMark), slot(screen.Outcome, screen.Good))},
		{Kind: screen.Output, Pattern: screen.Pattern{Rows: []screen.Row{
			{Indent: outputIndent, Pieces: []screen.Piece{slot(screen.Earlier, screen.Muted)}},
			{Indent: outputIndent, Pieces: []screen.Piece{{Slot: screen.Lines, Role: screen.Muted, Faint: true}}},
			{Indent: outputIndent, Pieces: []screen.Piece{slot(screen.Saved, screen.Muted), slot(screen.Path, screen.Plain)}},
		}}},
		{Kind: screen.OwnOutput, Pattern: screen.Pattern{Rows: []screen.Row{
			{Indent: outputIndent, Pieces: []screen.Piece{slot(screen.Notes, screen.Muted)}},
			{Indent: outputIndent, Pieces: []screen.Piece{slot(screen.Lines, screen.Plain)}},
		}}},
		{Kind: screen.Answer, Pattern: oneRow(0, mark(answerMark, screen.FromModel), slot(screen.Blocks, screen.Plain))},
		{Kind: screen.Heading, Pattern: oneRow(0, screen.Piece{Slot: screen.Words, Role: screen.Active, Bold: true})},
		{Kind: screen.Paragraph, Pattern: oneRow(0, slot(screen.Words, screen.Plain))},
		{Kind: screen.Bullet, Pattern: oneRow(0, quietMark(bulletMark), slot(screen.Blocks, screen.Plain))},
		{Kind: screen.Numbered, Pattern: oneRow(0, slot(screen.Number, screen.Muted), slot(screen.Blocks, screen.Plain))},
		{Kind: screen.Quote, Pattern: screen.Pattern{Rows: []screen.Row{{EachRow: true, Pieces: []screen.Piece{quietMark(quoteMark), slot(screen.Blocks, screen.Plain)}}}}},
		{Kind: screen.Break, Pattern: oneRow(0, ruledMark(lineMark))},
		{Kind: screen.Strong, Pattern: oneRow(0, screen.Piece{Slot: screen.Words, Role: screen.Plain, Bold: true})},
		{Kind: screen.Emphasis, Pattern: oneRow(0, screen.Piece{Slot: screen.Words, Role: screen.Plain, Italic: true})},
		{Kind: screen.CodeWords, Pattern: oneRow(0, slot(screen.Words, screen.Code))},
		{Kind: screen.Link, Pattern: oneRow(0, slot(screen.Label, screen.Plain), slot(screen.Address, screen.Muted))},
		{Kind: screen.CodeBlock, Pattern: oneRow(indent, slot(screen.Lines, screen.Code))},
		{Kind: screen.Table, Pattern: screen.Pattern{Rows: []screen.Row{
			{Pieces: []screen.Piece{{Slot: screen.Head, Role: screen.Plain, Bold: true}}, Between: ruledMark(columnMark)},
			{Pieces: []screen.Piece{ruledMark(lineMark)}, Between: ruledMark(crossMark)},
			{Pieces: []screen.Piece{slot(screen.Cells, screen.Plain)}, Between: ruledMark(columnMark)},
		}}},
		{Kind: screen.Header, Pattern: oneRow(indent, screen.Piece{Slot: screen.Product, Role: screen.Active, Bold: true}, slot(screen.Version, screen.Muted))},
		{Kind: screen.Working, Pattern: oneRow(0, slot(screen.What, screen.Plain), slot(screen.Elapsed, screen.Muted), slot(screen.Keys, screen.Muted))},
		{Kind: screen.Hint, Pattern: oneRow(indent, slot(screen.Words, screen.Muted))},
		{Kind: screen.Waiting, Pattern: screen.Pattern{Rows: []screen.Row{
			{Indent: indent, Pieces: []screen.Piece{slot(screen.Label, screen.Muted), slot(screen.Words, screen.Plain)}},
			{Indent: indent, Pieces: []screen.Piece{slot(screen.Rest, screen.Muted)}},
		}}},
		{Kind: screen.ListRow, Pattern: oneRow(indent, screen.Piece{Mark: selectedMark, Role: screen.Active}, slot(screen.RowSelected, screen.Active), slot(screen.RowName, screen.Plain), slot(screen.RowValue, screen.Plain), slot(screen.RowNote, screen.Muted), slot(screen.RowInUse, screen.Active), screen.Piece{Slot: screen.RowTitle, Role: screen.Plain, Bold: true})},
		{Kind: screen.ReportRow, Pattern: oneRow(0, slot(screen.RowName, screen.Plain), slot(screen.RowValue, screen.Plain), slot(screen.RowNote, screen.Muted), screen.Piece{Slot: screen.RowTitle, Role: screen.Plain, Bold: true})},
	}}
}

func ruledMark(name string) screen.Piece {
	return screen.Piece{Mark: name, Role: screen.Rule}
}

func quietMark(name string) screen.Piece {
	return screen.Piece{Mark: name, Role: screen.Muted}
}

func mark(name string, role screen.Role) screen.Piece {
	return screen.Piece{Mark: name, Role: role, Bold: true}
}

func slot(name screen.Slot, role screen.Role) screen.Piece {
	return screen.Piece{Slot: name, Role: role}
}

func oneRow(indent int, pieces ...screen.Piece) screen.Pattern {
	return screen.Pattern{Rows: []screen.Row{{Indent: indent, Pieces: pieces}}}
}
