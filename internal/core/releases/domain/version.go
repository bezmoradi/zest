package domain

import (
	"strconv"
	"strings"
)

const maxVersionLength = 64

type Version struct {
	major, minor, patch int
	pre, build          string
	since               int
	local               bool
}

func ParseVersion(text string) (Version, bool) {
	if len(text) > maxVersionLength || !strings.HasPrefix(text, "v") {
		return Version{}, false
	}
	rest, build, hasBuild := strings.Cut(text[1:], "+")
	if hasBuild && !validIdentifiers(build) {
		return Version{}, false
	}
	core, pre, hasPre := strings.Cut(rest, "-")
	if hasPre && !validIdentifiers(pre) {
		return Version{}, false
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return Version{}, false
	}
	var numbers [3]int
	for i, part := range parts {
		if part == "" || strings.Trim(part, "0123456789") != "" || (len(part) > 1 && part[0] == '0') {
			return Version{}, false
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return Version{}, false
		}
		numbers[i] = n
	}
	v := Version{major: numbers[0], minor: numbers[1], patch: numbers[2], pre: pre, build: build}
	v.since, v.local = describeSuffix(pre)
	return v, true
}

func describeSuffix(pre string) (int, bool) {
	rest, dirty := strings.CutSuffix(pre, "dirty")
	if dirty {
		if rest == "" {
			return 0, true
		}
		if rest, dirty = strings.CutSuffix(rest, "-"); !dirty {
			return 0, false
		}
	}
	count, hash, ok := strings.Cut(rest, "-g")
	if !ok || hash == "" || strings.Trim(hash, "0123456789abcdef") != "" || count == "" || strings.Trim(count, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(count)
	if err != nil {
		return 0, false
	}
	return n, true
}

func ParseReleaseTag(text string) (Version, bool) {
	v, ok := ParseVersion(text)
	if !ok || v.pre != "" || v.build != "" {
		return Version{}, false
	}
	return v, true
}

func validIdentifiers(pre string) bool {
	if pre == "" {
		return false
	}
	for _, r := range pre {
		if (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '.' && r != '-' {
			return false
		}
	}
	return true
}

func (v Version) NewerThan(other Version) bool {
	for _, d := range [3]int{v.major - other.major, v.minor - other.minor, v.patch - other.patch} {
		if d != 0 {
			return d > 0
		}
	}
	if v.local || other.local {
		return v.since > other.since
	}
	return v.pre == "" && other.pre != ""
}

func (v Version) Number() string {
	return strings.TrimPrefix(v.String(), "v")
}

func (v Version) String() string {
	text := "v" + strconv.Itoa(v.major) + "." + strconv.Itoa(v.minor) + "." + strconv.Itoa(v.patch)
	if v.pre != "" {
		text += "-" + v.pre
	}
	if v.build != "" {
		text += "+" + v.build
	}
	return text
}
