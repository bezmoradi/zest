package local

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

const (
	outputPipeBytes  = 1 << 20
	outputReadBytes  = 1 << 20
	smallOutputRead  = 16 << 10
	smallOutputPause = time.Millisecond
)

type outputPipe struct {
	data   int
	stop   int
	writer *os.File
	quit   *os.File
	done   chan error
	batch  bool
}

func (r *Runner) openOutputPipe(ctx context.Context) (*outputPipe, error) {
	data, err := newPipe()
	if err != nil {
		return nil, fmt.Errorf("create the output pipe: %w", err)
	}
	grown, err := growPipe(data[0], outputPipeBytes)
	if err != nil {
		r.cfg.Warn(ctx, "a command's output pipe keeps its default size, so reading a flood of output costs more CPU time", "error", err.Error())
	}
	stop, err := newPipe()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("create the output pipe's stop signal: %w", err), closeFDs(data[0], data[1]))
	}
	return &outputPipe{
		data:   data[0],
		stop:   stop[0],
		writer: os.NewFile(uintptr(data[1]), "output"),
		quit:   os.NewFile(uintptr(stop[1]), "output stop"),
		done:   make(chan error, 1),
		batch:  grown,
	}, nil
}

func (p *outputPipe) closeWriter() error {
	if err := p.writer.Close(); err != nil {
		return fmt.Errorf("close the output pipe's write end: %w", err)
	}
	return nil
}

func (p *outputPipe) discard() error {
	return errors.Join(p.closeWriter(), p.quit.Close(), closeFDs(p.data, p.stop))
}

func (p *outputPipe) drain(keep func([]byte)) {
	p.done <- errors.Join(p.copy(keep), closeFDs(p.data, p.stop))
}

func (p *outputPipe) copy(keep func([]byte)) error {
	buf := make([]byte, outputReadBytes)
	fds := []unix.PollFd{{Fd: int32(p.data), Events: unix.POLLIN}, {Fd: int32(p.stop), Events: unix.POLLIN}}
	for {
		if _, err := retryInterrupted(func() (int, error) { return unix.Poll(fds, -1) }); err != nil {
			return fmt.Errorf("wait for output: %w", err)
		}
		if fds[1].Revents != 0 {
			return nil
		}
		n, err := retryInterrupted(func() (int, error) { return unix.Read(p.data, buf) })
		if err != nil {
			return fmt.Errorf("read output: %w", err)
		}
		if n == 0 {
			return nil
		}
		keep(buf[:n])
		if p.batch && n < smallOutputRead {
			time.Sleep(smallOutputPause)
		}
	}
}

func waitOutputs(grace time.Duration, pipes ...*outputPipe) error {
	ctx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	var errs []error
	for _, p := range pipes {
		select {
		case err := <-p.done:
			errs = append(errs, err, p.quit.Close())
			continue
		case <-ctx.Done():
		}
		quitErr := p.quit.Close()
		errs = append(errs, <-p.done, quitErr)
	}
	return errors.Join(errs...)
}

func retryInterrupted(call func() (int, error)) (int, error) {
	for {
		n, err := call()
		if !errors.Is(err, unix.EINTR) {
			return n, err
		}
	}
}

func closeFDs(fds ...int) error {
	var errs []error
	for _, fd := range fds {
		if err := unix.Close(fd); err != nil {
			errs = append(errs, fmt.Errorf("close descriptor %d: %w", fd, err))
		}
	}
	return errors.Join(errs...)
}
