package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	inputEnd     = "zest: end of input"
	inputEndWait = 500 * time.Millisecond
)

type typedAt struct {
	msg tea.Msg
	at  time.Time
	seq int
}

type typedInput struct {
	*os.File
	bytes     *io.PipeWriter
	decoder   *tea.Program
	ended     chan error
	allRead   chan struct{}
	releasing atomic.Bool
	mu        sync.Mutex
	arrived   *sync.Cond
	waiting   []typedAt
	sent      int
	read      int
	readAt    time.Time
	closed    bool
}

func newTypedInput(in *os.File) *typedInput {
	reader, writer := io.Pipe()
	i := &typedInput{File: in, bytes: writer, ended: make(chan error, 1), allRead: make(chan struct{}, 1)}
	i.arrived = sync.NewCond(&i.mu)
	i.decoder = tea.NewProgram(inputDecoder{input: i}, tea.WithInput(reader), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler(), tea.WithEnvironment(programEnviron()))
	go func() {
		_, err := i.decoder.Run()
		i.ended <- errors.Join(err, reader.CloseWithError(os.ErrClosed))
	}()
	return i
}

func (i *typedInput) Read(p []byte) (int, error) {
	n, err := i.File.Read(p)
	i.mu.Lock()
	i.readAt = time.Now()
	i.mu.Unlock()
	if _, writeErr := i.bytes.Write(p[:n]); writeErr != nil {
		return 0, fmt.Errorf("pass the terminal's input on: %w", writeErr)
	}
	if i.releasing.Load() {
		return n, err
	}
	return 0, err
}

func (i *typedInput) release() {
	if i != nil {
		i.releasing.Store(true)
	}
}

func (i *typedInput) resume() {
	if i != nil {
		i.releasing.Store(false)
	}
}

func fromTypedInput(_ tea.Model, msg tea.Msg) tea.Msg {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		return nil
	}
	return msg
}

func (i *typedInput) deliverTo(p *tea.Program) {
	for {
		next, ok := i.next()
		if !ok {
			return
		}
		switch next.msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg:
			p.Send(next)
		default:
			p.Send(next.msg)
			i.took(next.seq)
		}
	}
}

func (i *typedInput) took(seq int) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for len(i.waiting) > 0 && i.waiting[0].seq <= seq {
		i.waiting[0] = typedAt{}
		i.waiting = i.waiting[1:]
	}
}

func (i *typedInput) next() (typedAt, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for i.sent == i.read && !i.closed {
		i.arrived.Wait()
	}
	if i.closed {
		return typedAt{}, false
	}
	next := i.waiting[len(i.waiting)-(i.read-i.sent)]
	i.sent = next.seq
	return next, true
}

func (i *typedInput) add(msg tea.Msg) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.read++
	i.waiting = append(i.waiting, typedAt{msg: msg, at: i.readAt, seq: i.read})
	i.arrived.Signal()
}

func (i *typedInput) keyWaits() bool {
	if i == nil {
		return false
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	return slices.ContainsFunc(i.waiting, func(w typedAt) bool {
		_, key := w.msg.(tea.KeyPressMsg)
		return key
	})
}

func (i *typedInput) typesBefore(end time.Time) bool {
	if i == nil {
		return false
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	for _, w := range i.waiting {
		if !w.at.Before(end) {
			return false
		}
		switch msg := w.msg.(type) {
		case tea.KeyPressMsg:
			_, types := burstText(msg)
			return types
		case tea.PasteMsg:
			return false
		}
	}
	return false
}

func (i *typedInput) close() ([]heldMsg, error) {
	i.mu.Lock()
	i.closed = true
	i.arrived.Signal()
	i.mu.Unlock()
	err := i.readToEnd()
	i.decoder.Quit()
	if endErr := <-i.ended; endErr != nil {
		err = errors.Join(err, fmt.Errorf("decode the terminal's input: %w", endErr))
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	left := make([]heldMsg, 0, len(i.waiting))
	for _, w := range i.waiting {
		if typedByUser(w.msg) {
			left = append(left, heldMsg{msg: w.msg, at: w.at})
		}
	}
	return left, err
}

func (i *typedInput) readToEnd() error {
	if _, err := io.WriteString(i.bytes, ansi.BracketedPasteEnd+ansi.SetSystemClipboard(inputEnd)); err != nil {
		return fmt.Errorf("read the terminal's input to its end: %w", err)
	}
	if !waitFor(i.allRead, inputEndWait) {
		return errors.New("the last keys typed before Zest closed may be missing from what you hadn't sent")
	}
	return nil
}

type inputDecoder struct {
	input *typedInput
}

func (d inputDecoder) Init() tea.Cmd {
	return nil
}

func (d inputDecoder) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.EnvMsg, tea.ColorProfileMsg, tea.WindowSizeMsg:
	case tea.ClipboardMsg:
		if msg.Content == inputEnd {
			select {
			case d.input.allRead <- struct{}{}:
			default:
			}
		}
	default:
		d.input.add(msg)
	}
	return d, nil
}

func (d inputDecoder) View() tea.View {
	return tea.View{}
}
