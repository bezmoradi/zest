package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/bezmoradi/zest/configs"
)

const firstRunNotice = `Zest runs commands and edits files with the permissions of your operating-system account. Your project folder is only where commands start; it is not a sandbox. Commands can read other files, use the network, and reach anything your account can, and a command can leave a process running after Zest stops it. Review each command before you approve it. --yes skips that review. For stronger isolation, zest --isolate runs each command in a container that sees only this folder and has no network, or run Zest itself inside a virtual machine.`

func showFirstRunNotice(paths configs.Paths, stderr io.Writer) {
	if text, ok := takeFirstRunNotice(paths); ok {
		_, _ = fmt.Fprintf(stderr, "zest: %s\n\n", text)
	}
}

func takeFirstRunNotice(paths configs.Paths) (string, bool) {
	stamp := filepath.Join(paths.State, "first-run-notice-shown")
	if _, err := os.Stat(stamp); err == nil || !errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	f, err := os.OpenFile(stamp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err == nil {
		_ = f.Close()
	}
	return firstRunNotice, true
}
