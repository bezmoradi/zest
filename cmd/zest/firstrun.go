package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/bezmoradi/zest/configs"
)

const firstRunNotice = `Zest runs commands and edits files with the permissions of your operating-system account. Your project folder is only where commands start; it is not a sandbox. Commands can read other files, use the network, and reach anything your account can, and a command can leave a process running after Zest stops it. Review each command before you approve it. The allowlist and --yes skip that review. For stronger isolation, use zest --isolate, or run Zest inside a container or virtual machine.`

func showFirstRunNotice(paths configs.Paths, stderr io.Writer) error {
	text, ok, err := takeFirstRunNotice(paths)
	if err != nil || !ok {
		return err
	}
	if _, err := fmt.Fprintf(stderr, "zest: %s\n\n", text); err != nil {
		return fmt.Errorf("writing the first-run notice to stderr: %w", err)
	}
	return nil
}

func takeFirstRunNotice(paths configs.Paths) (string, bool, error) {
	first, err := firstTime(paths, "first-run-notice-shown")
	if err != nil || !first {
		return "", false, err
	}
	return firstRunNotice, true, nil
}

func firstTime(paths configs.Paths, stampName string) (bool, error) {
	path := filepath.Join(paths.State, stampName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("recording %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return false, fmt.Errorf("recording %s: %w", path, err)
	}
	return true, nil
}
