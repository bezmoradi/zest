package terminal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/bezmoradi/zest/internal/core/contracts"
	"github.com/bezmoradi/zest/internal/core/permission/domain"
	"github.com/bezmoradi/zest/internal/core/permission/ports"
)

const (
	waitStep       = 100 * time.Millisecond
	maxAnswerBytes = 64
	invalidAnswer  = "\x00"
	minBlankRun    = 3
	inputLead      = "  │ "
)

var errAnswerTooLong = errors.New("answer too long")

type Config struct {
	Sanitizer contracts.Sanitizer
	Waiting   func() error
}

type Prompter struct {
	sanitizer contracts.Sanitizer
	waiting   func() error
}

var _ ports.Prompter = (*Prompter)(nil)

func New(cfg Config) *Prompter {
	return &Prompter{sanitizer: cfg.Sanitizer, waiting: cfg.Waiting}
}

func (p *Prompter) open() (*os.File, error) {
	tty, err := Open()
	if err != nil {
		return nil, err
	}
	if err := p.waiting(); err != nil {
		return nil, errors.Join(err, closeTTY(tty))
	}
	return tty, nil
}

func (p *Prompter) Ask(ctx context.Context, req domain.ApprovalRequest) (_ domain.Answer, err error) {
	tty, err := p.open()
	if err != nil {
		return domain.Answer{}, err
	}
	defer func() { err = errors.Join(err, closeTTY(tty)) }()
	l := newTTYLine(ctx, tty, p.sanitizer.Width)

	intro := l.question(p.describe(req), p.why(req))
	if req.Notice != "" {
		intro = "\n" + l.wrap(p.sanitizer.Sanitize(req.Notice)) + "\n" + intro
	}
	if err := l.write(intro); err != nil {
		return domain.Answer{}, err
	}
	if err := l.warnTall(intro, p.sanitizer.Width); err != nil {
		return domain.Answer{}, err
	}
	question, retry := "Allow? [Y]es once / [N]o or Enter: ", "Please answer Y or N.\n"
	switch {
	case req.Offer.AlwaysAllow && req.Action.AllowsWholeTool():
		question, retry = "Allow? [Y]es once / [A]lways allow this tool / [N]o or Enter: ", "Please answer Y, A or N.\n"
	case req.Offer.AllowSession:
		question, retry = "Allow? [Y]es once / [S]ame command for this run / [A]lways / [N]o or Enter: ", "Please answer Y, S, A or N.\n"
	}
	if len(req.Batch) > 0 {
		retry = strings.TrimSuffix(retry, ".\n") + ", or B to see all " + strconv.Itoa(len(req.Batch)+1) + ".\n"
	}
	for {
		answer, err := l.ask(question)
		if err != nil {
			return domain.Answer{}, err
		}
		switch answer {
		case "y", "yes":
			return domain.Answer{Choice: domain.ChoiceAllowOnce}, nil
		case "", "n", "no":
			return domain.Answer{Choice: domain.ChoiceDeny}, nil
		case "a", "always":
			if req.Offer.AlwaysAllow && req.Action.AllowsWholeTool() {
				return domain.Answer{Choice: domain.ChoiceAlwaysAllow}, nil
			}
			if req.Offer.AlwaysAllow {
				entry, ok, err := p.chooseEntry(l, req)
				if err != nil {
					return domain.Answer{}, err
				}
				if ok {
					return domain.Answer{Choice: domain.ChoiceAlwaysAllow, Entry: entry}, nil
				}
				continue
			}
		case "s", "same":
			if req.Offer.AllowSession {
				return domain.Answer{Choice: domain.ChoiceAllowSession}, nil
			}
		case "b":
			if len(req.Batch) > 0 {
				choice, err := p.askBatch(l, req)
				if err != nil || choice != 0 {
					return domain.Answer{Choice: choice}, err
				}
				if err := l.write(l.question(p.describe(req), p.why(req))); err != nil {
					return domain.Answer{}, err
				}
				continue
			}
		}
		if err := l.write(l.wrap(retry)); err != nil {
			return domain.Answer{}, err
		}
	}
}

func (p *Prompter) chooseEntry(l ttyLine, req domain.ApprovalRequest) (domain.Entry, bool, error) {
	choices := req.Offer.Entries
	if len(choices) == 0 {
		return domain.Entry{}, false, nil
	}
	index, shown := 0, -1
	for {
		if index != shown {
			text := fmt.Sprintf("  adds:    %s\n", p.line(choices[index].Typed()))
			if means := choices[index].PrefixMeans(); means != "" {
				text += fmt.Sprintf("  allows:  %s\n", p.line(means))
			}
			text += fmt.Sprintf("  to:      %s\n", p.line(req.Offer.AllowlistPath))
			if err := l.write(l.rows(text)); err != nil {
				return domain.Entry{}, false, err
			}
			shown = index
		}
		answer, err := l.ask("Add it to the allowlist and run? [Y]es / [P]refix entry / [N]o or Enter, go back: ")
		if err != nil {
			return domain.Entry{}, false, err
		}
		switch answer {
		case "y", "yes":
			return choices[index], true, nil
		case "p", "prefix":
			index = (index + 1) % len(choices)
			continue
		case "", "n", "no":
			return domain.Entry{}, false, nil
		}
		if err := l.write(l.wrap("Please answer Y, P or N.\n")); err != nil {
			return domain.Entry{}, false, err
		}
	}
}

func (p *Prompter) Report(_ context.Context, effect domain.Effect) error {
	reason := ""
	if effect.Err != nil {
		reason = p.sanitizer.Sanitize(effect.Err.Error())
	}
	text := effect.Describe(p.line(effect.Path), reason)
	if effect.Kind == domain.EffectSessionGranted {
		text = "allowed " + p.exact(effect.Entry.Typed()) + " for the rest of this run"
	}
	if text == "" {
		return nil
	}
	if back := effect.TakenBackWith(); back != "" {
		text += "\n" + back
	}
	if effect.Warning != "" {
		text += "\nwarning: " + p.sanitizer.Sanitize(effect.Warning)
	}
	tty, err := os.OpenFile(ttyPath, os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("opening the terminal to show %q: %w", text, err)
	}
	_, err = io.WriteString(tty, newTTYLine(context.Background(), tty, p.sanitizer.Width).wrap(text)+"\n")
	if err != nil {
		err = fmt.Errorf("showing %q on the terminal: %w", text, err)
	}
	return errors.Join(err, closeTTY(tty))
}

type ttyLine struct {
	ctx   context.Context
	tty   *os.File
	fd    int
	cols  int
	width func(string) int
}

func newTTYLine(ctx context.Context, tty *os.File, width func(string) int) ttyLine {
	l := ttyLine{ctx: ctx, tty: tty, fd: int(tty.Fd()), width: width}
	if size, err := unix.IoctlGetWinsize(l.fd, unix.TIOCGWINSZ); err == nil {
		l.cols = int(size.Col)
	}
	return l
}

func (l ttyLine) wrap(text string) string {
	return wrapProse(text, l.cols, l.width)
}

func (l ttyLine) rows(text string) string {
	return wrapRows(text, l.cols, l.width)
}

func (l ttyLine) question(what, why string) string {
	return l.rows(what + l.wrap(why))
}

func (l ttyLine) warnTall(shown string, width func(string) int) error {
	size, err := unix.IoctlGetWinsize(l.fd, unix.TIOCGWINSZ)
	if err != nil {
		return l.write(l.wrap(fmt.Sprintf("(the request above is %d lines, and the window's size can't be read: %v; scroll up to read all of it before you answer)\n", strings.Count(shown, "\n"), err)))
	}
	rows := shownRows(shown, int(size.Col), width)
	if size.Row == 0 || rows < int(size.Row)-1 {
		return nil
	}
	return l.write(l.wrap(fmt.Sprintf("(the request above takes %d rows, more than this window's %d: scroll up to read all of it before you answer)\n", rows, size.Row)))
}

func shownRows(text string, cols int, width func(string) int) int {
	rows := 0
	for line := range strings.SplitSeq(strings.TrimSuffix(text, "\n"), "\n") {
		w := width(line)
		if cols <= 0 || w <= cols {
			rows++
			continue
		}
		rows += (w + cols - 1) / cols
	}
	return rows
}

func (l ttyLine) write(text string) error {
	if _, err := io.WriteString(l.tty, text); err != nil {
		return fmt.Errorf("write approval prompt: %w", err)
	}
	return nil
}

func (l ttyLine) ask(question string) (string, error) {
	text, err := l.line(question, maxAnswerBytes)
	return strings.ToLower(strings.TrimSpace(text)), err
}

func readLine(ctx context.Context, fd, most int) (string, error) {
	var line []byte
	tooLong := false
	var buf [256]byte
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		ready, err := waitReadable(fd, waitStep)
		if err != nil && !errors.Is(err, unix.EINTR) {
			return "", err
		}
		if !ready {
			continue
		}
		n, err := unix.Read(fd, buf[:])
		if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) {
			continue
		}
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "", io.EOF
		}
		chunk := buf[:n]
		end := len(chunk)
		for i, b := range chunk {
			if b == '\n' {
				end = i
				break
			}
		}
		if len(line)+end > most {
			tooLong = true
		} else {
			line = append(line, chunk[:end]...)
		}
		if end < len(chunk) {
			if tooLong {
				return "", errAnswerTooLong
			}
			return string(line), nil
		}
	}
}

func (p *Prompter) askBatch(l ttyLine, req domain.ApprovalRequest) (domain.Choice, error) {
	calls := append([]domain.ApprovalRequest{req}, req.Batch...)
	n := len(calls)
	var b strings.Builder
	fmt.Fprintf(&b, "\nZest needs your approval for %d calls in this reply. Each is shown in full.\n", n)
	for i, call := range calls {
		what := "run a command"
		if call.Action.Kind == domain.ActionEdit {
			what = "apply an edit"
		}
		fmt.Fprintf(&b, "\nCall %d of %d: %s\n", i+1, n, what)
		b.WriteString(p.body(call))
		b.WriteString(p.flags(call))
		b.WriteString(p.reason(call))
	}
	shown := l.rows(b.String())
	if err := l.write(shown); err != nil {
		return 0, err
	}
	if err := l.warnTall(shown, p.sanitizer.Width); err != nil {
		return 0, err
	}
	question := fmt.Sprintf("Allow all %d? [Y]es, these %d once / [N]o to all %d, or Enter / [O]ne at a time: ", n, n, n)
	for {
		answer, err := l.ask(question)
		if err != nil {
			return 0, err
		}
		switch answer {
		case "y", "yes":
			return domain.ChoiceAllowBatch, nil
		case "", "n", "no":
			return domain.ChoiceDenyBatch, nil
		case "o", "one":
			return 0, nil
		}
		if err := l.write(l.wrap("Please answer Y, N or O.\n")); err != nil {
			return 0, err
		}
	}
}

func (p *Prompter) asker(req domain.ApprovalRequest) string {
	if req.Extension == "" {
		return ""
	}
	return "  asked by the extension " + p.line(req.Extension) + "\n"
}

func (p *Prompter) why(req domain.ApprovalRequest) string {
	return p.flags(req) + p.asker(req) + p.reason(req) + p.others(req)
}

func (p *Prompter) flags(req domain.ApprovalRequest) string {
	var b strings.Builder
	for _, line := range req.Flags() {
		b.WriteString(hanging("  ⚑ ", "    ", p.sanitizer.Sanitize(line)))
	}
	return b.String()
}

func (p *Prompter) reason(req domain.ApprovalRequest) string {
	if req.Reason == "" {
		return ""
	}
	return hanging("  why:     ", "           ", p.sanitizer.Sanitize(req.Reason))
}

func hanging(lead, indent, text string) string {
	return lead + strings.ReplaceAll(text, "\n", "\n"+indent) + "\n"
}

func (p *Prompter) others(req domain.ApprovalRequest) string {
	n := len(req.Batch)
	if n == 0 {
		return ""
	}
	calls, need := "calls", "need"
	if n == 1 {
		calls, need = "call", "needs"
	}
	return fmt.Sprintf("  others:  %d more %s in this reply %s approval: answer B to see all %d and allow or deny them together\n", n, calls, need, n+1)
}

func (p *Prompter) describe(req domain.ApprovalRequest) string {
	switch req.Action.Kind {
	case domain.ActionEdit:
		if req.Action.Edit.Change != "" {
			return "\nZest needs your approval to change a file.\n" + p.body(req)
		}
		return "\nZest needs your approval to apply an edit.\n" + p.body(req)
	case domain.ActionMCP:
		return "\nZest needs your approval to call an MCP tool.\n" + p.body(req)
	case domain.ActionExtension:
		return "\nZest needs your approval to call an extension tool.\n" + p.body(req)
	case domain.ActionRead:
		return "\nZest needs your approval to read a file.\n" + p.body(req)
	case domain.ActionSearch:
		return "\nZest needs your approval to search a folder.\n" + p.body(req)
	}
	if req.Action.OnlyHooksAsk() {
		return "\nZest needs your approval for a tool call.\n" + p.body(req)
	}
	if req.Action.Background {
		return "\nZest needs your approval to run a command in the background: it " + domain.BackgroundLifetime + ".\n" + p.body(req)
	}
	return "\nZest needs your approval to run a command.\n" + p.body(req)
}

func (p *Prompter) body(req domain.ApprovalRequest) string {
	switch req.Action.Kind {
	case domain.ActionEdit:
		return p.describeEdit(req)
	case domain.ActionMCP:
		return p.describeMCP(req)
	case domain.ActionExtension:
		return p.describeExtension(req.Action)
	case domain.ActionRead:
		return p.describeRead(req.Action.Read)
	case domain.ActionSearch:
		return p.describeSearch(req.Action)
	}
	if req.Action.OnlyHooksAsk() {
		return p.describeAskedCall(req.Action)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  tool:    %s\n", p.line(req.Action.Tool))
	fmt.Fprintf(&b, "  runs in: %s\n", p.line(req.RunsIn()))
	p.block(&b, "command", req.Action.Command)
	if req.Action.Input.Given() {
		p.input(&b, req.Action.Input)
	}
	if len(req.Shell.Hints) > 0 {
		hints := make([]string, len(req.Shell.Hints))
		for i, h := range req.Shell.Hints {
			hints[i] = string(h)
		}
		fmt.Fprintf(&b, "  note:    %s\n", strings.Join(hints, " · "))
	}
	if req.Shell.PathTrap != "" {
		fmt.Fprintf(&b, "  PATH:    %s\n", p.line(req.Shell.PathTrap))
	}
	return b.String()
}

func (p *Prompter) describeEdit(req domain.ApprovalRequest) string {
	change := req.Action.Edit
	var b strings.Builder
	fmt.Fprintf(&b, "  file:    %s\n", p.line(change.Path))
	if change.Target != "" {
		fmt.Fprintf(&b, "  leads to: %s\n", p.line(change.Target))
	}
	fmt.Fprintf(&b, "  where:   %s\n", change.Location.Describe())
	if change.Change != "" {
		fmt.Fprintf(&b, "  change:  %s\n", p.line(change.Change))
		return b.String()
	}
	if change.Location == domain.LocationOutside || change.Diff == "" {
		removed, added := domain.MarkSpacingChanges(strings.Split(p.exactText(change.OldText), "\n"), strings.Split(p.exactText(change.NewText), "\n"))
		p.lines(&b, "old text", removed)
		p.lines(&b, "new text", added)
		return b.String()
	}
	p.lines(&b, "diff", domain.ShortenLongLines(domain.MarkDiffSpacing(strings.Split(strings.TrimSuffix(domain.EscapeMarks(p.sanitizer.RevealDiff(change.Diff, change.Path)), "\n"), "\n"))))
	return b.String()
}

func (p *Prompter) describeMCP(req domain.ApprovalRequest) string {
	call := req.Action.MCP
	var b strings.Builder
	fmt.Fprintf(&b, "  server:  %s\n", p.line(call.Server))
	fmt.Fprintf(&b, "  tool:    %s\n", p.line(call.Tool))
	p.block(&b, "arguments", call.Arguments)
	return b.String()
}

func (p *Prompter) describeExtension(a domain.Action) string {
	var b strings.Builder
	fmt.Fprintf(&b, "  tool:    %s\n", p.line(a.Tool))
	if doors := a.Extension.DoorsInQuestion(); doors != "" {
		fmt.Fprintf(&b, "  doors:   %s\n", p.line(doors))
	}
	p.block(&b, "input", a.Extension.Input)
	return b.String()
}

func (p *Prompter) describeRead(read domain.FileRead) string {
	var b strings.Builder
	fmt.Fprintf(&b, "  file:    %s\n", p.line(read.Path))
	if read.Linked {
		fmt.Fprintf(&b, "  leads to: %s\n", p.line(read.Real))
	}
	fmt.Fprintf(&b, "  where:   %s\n", read.Where())
	fmt.Fprintf(&b, "  lines:   %s\n", read.Range())
	return b.String()
}

func (p *Prompter) describeSearch(a domain.Action) string {
	var b strings.Builder
	fmt.Fprintf(&b, "  folder:  %s\n", p.line(a.Read.Path))
	if a.Read.Linked {
		fmt.Fprintf(&b, "  leads to: %s\n", p.line(a.Read.Real))
	}
	fmt.Fprintf(&b, "  where:   %s\n", a.Read.Where())
	fmt.Fprintf(&b, "  finds:   %s\n", p.line(a.Search.Describe("")))
	return b.String()
}

func (p *Prompter) describeAskedCall(a domain.Action) string {
	call, text := a.AskedCall()
	var b strings.Builder
	fmt.Fprintf(&b, "  call:    %s\n", p.line(call))
	if text != "" {
		p.block(&b, "text", text)
	}
	return b.String()
}

func (p *Prompter) block(b *strings.Builder, label, text string) {
	p.lines(b, label, p.textLines(text))
}

func (p *Prompter) textLines(text string) []string {
	return strings.Split(domain.MarkTabs(p.exactText(text)), "\n")
}

func (p *Prompter) lines(b *strings.Builder, label string, lines []string) {
	heading(b, label, len(lines))
	quote(b, valueIndent, lines)
}

func (p *Prompter) input(b *strings.Builder, in domain.CommandInput) {
	heading(b, "input", strings.Count(in.Hidden, "\n")+1)
	quote(b, inputLead, p.textLines(in.Head))
	if left := in.NotShown(); left != "" {
		fmt.Fprintf(b, "  %s\n", left)
		quote(b, inputLead, p.textLines(in.Tail))
	}
}

func heading(b *strings.Builder, label string, lines int) {
	if lines > 1 {
		fmt.Fprintf(b, "  %s (%d lines):\n", label, lines)
	} else {
		fmt.Fprintf(b, "  %s:\n", label)
	}
}

func quote(b *strings.Builder, lead string, lines []string) {
	for i := 0; i < len(lines); {
		blank := i
		for blank < len(lines) && strings.Trim(lines[blank], domain.Blanks+string(domain.MarkedTab)) == "" {
			blank++
		}
		if run := blank - i; run >= minBlankRun {
			fmt.Fprintf(b, "  [%d blank lines]\n", run)
			i = blank
			continue
		}
		fmt.Fprintf(b, "%s%s\n", lead, domain.SpacingShown(lines[i]))
		i++
	}
}

func (p *Prompter) exact(text string) string {
	return p.sanitizer.Reveal(text)
}

func (p *Prompter) exactText(text string) string {
	return domain.EscapeMarks(p.exact(text))
}

func (p *Prompter) line(text string) string {
	return p.sanitizer.RevealLine(text)
}
