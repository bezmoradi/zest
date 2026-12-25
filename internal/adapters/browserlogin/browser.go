package browserlogin

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

type Browser struct {
	ended chan error
}

func Open(address string, env []string) (*Browser, error) {
	argv := strings.Fields(os.Getenv("BROWSER"))
	if len(argv) == 0 {
		switch runtime.GOOS {
		case "darwin":
			argv = []string{"open"}
		default:
			argv = []string{"xdg-open"}
		}
	}
	cmd := exec.Command(argv[0], append(argv[1:], address)...)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	b := &Browser{ended: make(chan error, 1)}
	go func() {
		if err := cmd.Wait(); err != nil {
			b.ended <- fmt.Errorf("the browser command %s ended with %w", argv[0], err)
			return
		}
		b.ended <- nil
	}()
	return b, nil
}

func (b *Browser) Wait(ctx context.Context) error {
	select {
	case err := <-b.ended:
		return err
	case <-ctx.Done():
		return nil
	}
}

func (b *Browser) Failure() error {
	select {
	case err := <-b.ended:
		return err
	default:
		return nil
	}
}
