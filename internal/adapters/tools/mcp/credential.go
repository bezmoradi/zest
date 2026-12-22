package mcp

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	longestOrdinary = 3
	countedTokens   = "tokens"
	wholeNameOnly   = "code"
)

var (
	credentialWords = []string{
		"cookie", "key", "apikey", "token", "secret", "password", "passwd", "pwd", "pass", "passcode", "passphrase", "pat",
		"auth", "authorization", "authentication", "jwt", "bearer", "assertion", "credential", "sig", "signature",
	}
	credentialEndings = []string{"token", "secret", "password", "apikey", "accesskey"}
	commonValues      = []string{"true", "false", "none", "null", "oauth", "oauth2", "bearer", "basic"}
	keySchemes        = []string{"bearer", "basic", "token", "apikey"}
	nameBreak         = regexp.MustCompile(`[^\p{L}\p{N}]+|(\p{Ll})(\p{Lu})`)
)

func namesCredential(name string) bool {
	if strings.EqualFold(name, wholeNameOnly) {
		return true
	}
	unnumbered := strings.TrimRightFunc(name, func(r rune) bool { return !unicode.IsLetter(r) })
	words := strings.Fields(nameBreak.ReplaceAllString(unnumbered, "$1 $2"))
	if len(words) == 0 {
		return false
	}
	last := strings.ToLower(words[len(words)-1])
	if strings.HasSuffix(last, countedTokens) {
		return false
	}
	single := strings.TrimSuffix(last, "s")
	return slices.Contains(credentialWords, last) || slices.Contains(credentialWords, single) ||
		slices.ContainsFunc(credentialEndings, func(ending string) bool { return strings.HasSuffix(single, ending) })
}

func ordinaryValue(decoded string) bool {
	return utf8.RuneCountInString(decoded) <= longestOrdinary || slices.Contains(commonValues, strings.ToLower(decoded))
}

func splitScheme(value string) (scheme, credentials string, ok bool) {
	at := strings.IndexAny(value, " \t")
	if at < 0 {
		return "", "", false
	}
	return value[:at], strings.TrimLeft(value[at:], " \t"), true
}

func schemeCredentials(name, value string) (string, bool) {
	scheme, credentials, ok := splitScheme(value)
	anyScheme := strings.EqualFold(name, "Authorization") || strings.EqualFold(name, "Proxy-Authorization")
	return credentials, ok && (anyScheme || slices.Contains(keySchemes, strings.ToLower(scheme)))
}

func basicPair(value string) (user, password string, ok bool) {
	scheme, credentials, _ := splitScheme(value)
	req := http.Request{Header: http.Header{"Authorization": {scheme + " " + credentials}}}
	return req.BasicAuth()
}
