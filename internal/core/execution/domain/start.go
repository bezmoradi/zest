package domain

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const ArgsScript = `n=$1; shift; case $1 in */*) [ -e "$1" ];; *) command -v "$1" >/dev/null 2>&1;; esac || { printf '\n%s missing\n' "$n" >&2; exit 127; }; shopt -s execfail; exec "$@"; printf '\n%s\n' "$n" >&2; exit 127`

var (
	ErrCannotStart     = errors.New("the program couldn't start")
	ErrProgramNotFound = errors.New("the program wasn't found")
)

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
