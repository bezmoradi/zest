package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

type typedAt struct {
	msg tea.Msg
	at  time.Time
}

type typedInput struct {
	*os.File
	bytes   *io.PipeWriter
	decoder *tea.Program
	ended   chan error
	mu      sync.Mutex
	arrived *sync.Cond
	waiting []typedAt
	closed  bool
}

func newTypedInput(in *os.File) *typedInput {
	reader, writer := io.Pipe()
	i := &typedInput{File: in, bytes: writer, ended: make(chan error, 1)}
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
	if _, writeErr := i.bytes.Write(p[:n]); writeErr != nil {
		return 0, fmt.Errorf("pass the terminal's input on: %w", writeErr)
	}
	return 0, err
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
		}
		i.mu.Lock()
		i.waiting = i.waiting[1:]
		i.mu.Unlock()
	}
}

func (i *typedInput) next() (typedAt, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for len(i.waiting) == 0 && !i.closed {
		i.arrived.Wait()
	}
	if i.closed {
		return typedAt{}, false
	}
	return i.waiting[0], true
}

func (i *typedInput) add(msg tea.Msg) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.waiting = append(i.waiting, typedAt{msg: msg, at: time.Now()})
	i.arrived.Signal()
}

func (i *typedInput) waitsBefore(end time.Time) bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return len(i.waiting) > 0 && i.waiting[0].at.Before(end)
}

func (i *typedInput) close() error {
	i.mu.Lock()
	i.closed = true
	i.arrived.Signal()
	i.mu.Unlock()
	i.decoder.Quit()
	if err := <-i.ended; err != nil {
		return fmt.Errorf("decode the terminal's input: %w", err)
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
	switch msg.(type) {
	case tea.EnvMsg, tea.ColorProfileMsg, tea.WindowSizeMsg:
	default:
		d.input.add(msg)
	}
	return d, nil
}

func (d inputDecoder) View() tea.View {
	return tea.View{}
}
