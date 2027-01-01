package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/bezmoradi/zest/configs"
)

const (
	accountNotice   = "Zest edits files with the permissions of your operating-system account. Review each edit before you approve it: under `--isolate` only commands run in a container, and `--autopilot` skips that review."
	permissionsHint = "`/permissions` can let a command you often use, such as ls, run without asking"
	firstRunNotice  = "Zest isn't a sandbox: commands can reach anything your account can. Review each one, or use `zest --isolate`"
)

const (
	firstRunStamp         = "first-run-notice-shown"
	firstIsolatedRunStamp = "first-isolated-run-notice-shown"
	permissionsHintStamp  = "permissions-hint-shown"
	guideStartedStamp     = "guide-started"
)

func firstNotice(paths configs.Paths, isolated bool) (text, stamp string, err error) {
	first, err := firstTime(paths, firstRunStamp)
	if err != nil || !first {
		return "", "", err
	}
	if !isolated {
		return firstRunNotice, firstRunStamp, nil
	}
	first, err = firstTime(paths, firstIsolatedRunStamp)
	if err != nil || !first {
		return "", "", err
	}
	return accountNotice, firstIsolatedRunStamp, nil
}

func showFirstRunNotice(paths configs.Paths, isolated bool, stderr io.Writer) error {
	text, stamp, err := firstNotice(paths, isolated)
	if err != nil || text == "" {
		return err
	}
	if _, err := fmt.Fprintf(stderr, "zest: %s\n\n", text); err != nil {
		return fmt.Errorf("writing the first-run notice to stderr: %w", err)
	}
	return leaveStamp(paths, stamp)
}

func takeFirstRunNotice(paths configs.Paths, isolated bool) (string, bool, error) {
	text, stamp, err := firstNotice(paths, isolated)
	if err != nil || text == "" {
		return "", false, err
	}
	return text, true, leaveStamp(paths, stamp)
}

func takePermissionsHint(paths configs.Paths) (string, error) {
	first, err := firstTime(paths, permissionsHintStamp)
	if err != nil || !first {
		return "", err
	}
	return permissionsHint, leaveStamp(paths, permissionsHintStamp)
}

func firstTime(paths configs.Paths, stampName string) (bool, error) {
	path := filepath.Join(paths.State, stampName)
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("checking %s: %w", path, err)
	}
	return false, nil
}

func leaveStamp(paths configs.Paths, stampName string) error {
	path := filepath.Join(paths.State, stampName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("recording %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("recording %s: %w", path, err)
	}
	return nil
}
