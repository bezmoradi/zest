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

func showFirstRunNotice(paths configs.Paths, stderr io.Writer) {
	if text, ok := takeFirstRunNotice(paths); ok {
		_, _ = fmt.Fprintf(stderr, "zest: %s\n\n", text)
	}
}

func takeFirstRunNotice(paths configs.Paths) (string, bool) {
	if first, _ := firstTime(paths, "first-run-notice-shown"); !first {
		return "", false
	}
	return firstRunNotice, true
}

func firstTime(paths configs.Paths, stampName string) (first, recorded bool) {
	stamp := filepath.Join(paths.State, stampName)
	if _, err := os.Stat(stamp); !errors.Is(err, os.ErrNotExist) {
		return false, false
	}
	f, err := os.OpenFile(stamp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return true, false
	}
	_ = f.Close()
	return true, true
}
