package browserlogin

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

const openItYourself = "; open the address yourself"

func openBrowser(ctx context.Context, address string, env []string, note func(text string)) (done <-chan struct{}) {
	noted := make(chan struct{})
	ended, err := startBrowser(address, env)
	if err != nil {
		note("couldn't open a browser (" + err.Error() + ")" + openItYourself)
		close(noted)
		return noted
	}
	go func() {
		defer close(noted)
		select {
		case err := <-ended:
			if err != nil {
				note(err.Error() + openItYourself)
			}
		case <-ctx.Done():
		}
	}()
	return noted
}

func startBrowser(address string, env []string) (<-chan error, error) {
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
	ended := make(chan error, 1)
	go func() {
		if err := cmd.Wait(); err != nil {
			ended <- fmt.Errorf("the browser command %s ended with %w", argv[0], err)
			return
		}
		ended <- nil
	}()
	return ended, nil
}
