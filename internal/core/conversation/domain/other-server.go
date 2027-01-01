package domain

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	FormatResponses = "responses"
	FormatChat      = "chat"

	LocalSilence = 5 * time.Minute

	MostContextTokens = 1_000_000_000

	versionPath = "/v1"

	LongestServerName  = 32
	notAServerName     = "name"
	serverNameInPhrase = "a server's name is 1 to 32 lowercase letters, digits and hyphens, starts with a letter and isn't `name`"
)

var serverName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

func ServerFormats() []string {
	return []string{FormatResponses, FormatChat}
}

func FormatsToTry(known string) []string {
	if known != "" {
		return []string{known}
	}
	return ServerFormats()
}

func ServerNameProblem(name string, taken []string) string {
	switch {
	case len(name) > LongestServerName, name == notAServerName, !serverName.MatchString(name):
		return serverNameInPhrase
	case slices.Contains(taken, name):
		return fmt.Sprintf("the name %s is taken", name)
	}
	return ""
}

func (s Server) OnThisComputer() bool {
	return slices.Contains(loopbackHosts, s.Address)
}

func OnThisComputer(base string) bool {
	u, err := url.Parse(base)
	return err == nil && ServerOf(u).OnThisComputer()
}

func ServerSilence(base string, usual time.Duration) time.Duration {
	if OnThisComputer(base) {
		return LocalSilence
	}
	return usual
}

func ServerEndpoint(base string) (*url.URL, error) {
	if base == "" {
		return nil, errors.New("it is empty")
	}
	return Endpoint(base)
}

const (
	answerShare          = 4
	answerOfUnknownModel = 8192
	coreShare            = 2
)

func ServerWindow(measured, configured, listed int64) int64 {
	for _, window := range []int64{measured, configured, listed} {
		if window > 0 {
			return window
		}
	}
	return 0
}

func ServerAnswer(listed, window int64) int64 {
	switch {
	case listed > 0 && (window <= 0 || listed <= window/answerShare*2):
		return listed
	case window > 0:
		return max(window/answerShare, 1)
	}
	return answerOfUnknownModel
}

func TooSmallFor(window, instructions int64) bool {
	return window > 0 && instructions > window/coreShare
}

var windowInText = regexp.MustCompile(`(?i)maximum context length (?:is|of) (\d{3,9})`)

func WindowNamed(message string) int64 {
	found := windowInText.FindStringSubmatch(message)
	if found == nil {
		return 0
	}
	window, err := strconv.ParseInt(found[1], 10, 64)
	if err != nil {
		return 0
	}
	return window
}

func ServerAddresses(typed string) ([]string, error) {
	base := strings.TrimRight(strings.TrimSpace(typed), "/")
	u, err := ServerEndpoint(base)
	if err != nil {
		return nil, fmt.Errorf("the address can't be used: %w", err)
	}
	switch {
	case strings.HasSuffix(u.Path, versionPath):
		return []string{base}, nil
	case u.Path == "":
		return []string{base + versionPath, base}, nil
	}
	return []string{base, base + versionPath}, nil
}

func ContextSize(typed string) (int64, error) {
	size, err := strconv.ParseInt(strings.NewReplacer(",", "", " ", "").Replace(typed), 10, 64)
	if err != nil || size < 1 || size > MostContextTokens {
		return 0, fmt.Errorf("the context size is a whole number of tokens from 1 to %s, such as 32768", GroupDigits(MostContextTokens))
	}
	return size, nil
}
