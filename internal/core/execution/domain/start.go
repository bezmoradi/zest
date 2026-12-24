package domain

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const ArgsScript = `n=$1; shift; case $1 in */*) [ -e "$1" ];; *) command -v "$1" >/dev/null 2>&1;; esac || { printf '\n%s missing\n' "$n" >&2; exit 127; }; shopt -s execfail; exec "$@"; printf '\n%s\n' "$n" >&2; exit 127`

const StartedByHook = "ZEST_HOOK"

var (
	ErrCannotStart     = errors.New("the program couldn't start")
	ErrProgramNotFound = errors.New("the program wasn't found")
	ErrNotInContainer  = fmt.Errorf("%w in the container", ErrProgramNotFound)
)

func MissingProgram(err error, program string) string {
	return "its program " + CommandLine([]string{program}) + " " + notFound(err)
}

func notFound(err error) string {
	if errors.Is(err, ErrNotInContainer) {
		return "wasn't found in the container that --isolate runs it in, which holds only the image and the project folder"
	}
	return "wasn't found"
}

func StartReason(err error, program string) string {
	text := err.Error()
	switch {
	case errors.Is(err, ErrProgramNotFound):
		return "its program " + notFound(err)
	case strings.Contains(text, "bad interpreter: Permission denied"):
		return "its program's first line names an interpreter Zest isn't allowed to run"
	case strings.Contains(text, "bad interpreter"), strings.Contains(text, "required file not found"):
		return "its program's first line names an interpreter that doesn't exist, which Windows line ends also cause"
	case strings.Contains(text, "Is a directory"), strings.Contains(text, "is a directory"):
		return "its program is a folder"
	case strings.Contains(text, "Permission denied"):
		return "its program isn't executable: chmod +x " + CommandLine([]string{program}) + " makes it so"
	}
	return "its program couldn't start"
}

func StartMarker() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("make a start marker: %w", err)
	}
	return "zest-exec-failed-" + hex.EncodeToString(b[:]), nil
}

func StartFailure(res RunResult, marker string) error {
	if res.Signal != "" || res.ExitCode != 127 {
		return nil
	}
	text := string(res.Stderr.Tail)
	if !res.Stderr.Truncated() {
		text = string(res.Stderr.Head) + text
	}
	if strings.HasSuffix(text, "\n"+marker+" missing\n") {
		return ErrProgramNotFound
	}
	reason, found := strings.CutSuffix(text, "\n"+marker+"\n")
	if !found {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrCannotStart, strings.TrimSpace(reason))
}
