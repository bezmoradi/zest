package domain

import conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"

const (
	contextWorthShowing = 50
	contextNearlyFull   = 80
)

type ContextFill struct {
	Used      int64
	Window    int64
	CompactAt int64
}

func (f ContextFill) Percent() (percent int64, known bool) {
	if f.Used == 0 || f.Window == 0 {
		return 0, false
	}
	room := f.Window
	if f.CompactAt > 0 {
		room = min(room, f.CompactAt)
	}
	return min(f.Used*100/room, 100), true
}

func (f ContextFill) WorthShowing() bool {
	return f.reaches(contextWorthShowing)
}

func (f ContextFill) NearlyFull() bool {
	return f.reaches(contextNearlyFull)
}

func (f ContextFill) reaches(share int64) bool {
	percent, known := f.Percent()
	return known && percent >= share
}

type ContextSnapshot struct {
	ContextFill
	Model            string
	System           string
	Tools            []conversation.ToolSpec
	Instructions     string
	InstructionFiles []InstructionFile
	Skills           string
	Messages         []conversation.Message
	Compacted        bool
}
