package domain

import (
	"errors"
	"fmt"
	"net/netip"
	"path"
	"slices"
	"strings"
	"unicode"
)

const (
	maxDoorHostLength  = 253
	maxDoorLabelLength = 63
)

type DoorKind string

const (
	DoorFilesRead  DoorKind = "files.read"
	DoorFilesWrite DoorKind = "files.write"
	DoorHTTP       DoorKind = "http"
	DoorNetConnect DoorKind = "net.connect"
	DoorNetListen  DoorKind = "net.listen"
	DoorExec       DoorKind = "exec"
	DoorEnv        DoorKind = "env"
	DoorState      DoorKind = "state"
	DoorModel      DoorKind = "model"
	DoorUser       DoorKind = "user"
	DoorClock      DoorKind = "clock"
	DoorRandom     DoorKind = "random"
)

const (
	ProjectFolder = "{project}"
	AnyTarget     = "*"
)

var targetDoors = []DoorKind{DoorFilesRead, DoorFilesWrite, DoorHTTP, DoorNetConnect, DoorNetListen, DoorEnv}

var plainDoors = []DoorKind{DoorExec, DoorState, DoorModel, DoorUser, DoorClock, DoorRandom}

type Door struct {
	Kind   DoorKind
	Target string
}

func (d Door) String() string {
	if d.Target == "" {
		return string(d.Kind)
	}
	return string(d.Kind) + ":" + d.Target
}

func (d Door) Files() bool { return d.Kind == DoorFilesRead || d.Kind == DoorFilesWrite }

var ErrUnknownDoor = errors.New("unknown door")

func ParseDoor(text string) (Door, error) {
	name, target, hasTarget := strings.Cut(text, ":")
	kind := DoorKind(name)
	switch {
	case slices.Contains(plainDoors, kind):
		if hasTarget {
			return Door{}, fmt.Errorf("the door %s takes nothing after its name", kind)
		}
		return Door{Kind: kind}, nil
	case slices.Contains(targetDoors, kind):
		if !hasTarget || target == "" {
			return Door{}, fmt.Errorf("the door %s needs %s after a colon, such as %s", kind, targetWord(kind), doorExample(kind))
		}
		if problem := targetProblem(kind, target); problem != "" {
			return Door{}, fmt.Errorf("%s: %s", text, problem)
		}
		return Door{Kind: kind, Target: target}, nil
	}
	return Door{}, fmt.Errorf("%w %s", ErrUnknownDoor, name)
}

func targetWord(kind DoorKind) string {
	switch kind {
	case DoorFilesRead, DoorFilesWrite:
		return "a folder"
	case DoorNetListen:
		return "an IP address"
	case DoorEnv:
		return "a variable's name"
	}
	return "a host"
}

func doorExample(kind DoorKind) string {
	switch kind {
	case DoorFilesRead, DoorFilesWrite:
		return string(kind) + ":{project}"
	case DoorNetListen:
		return "net.listen:127.0.0.1"
	case DoorEnv:
		return "env:GITHUB_TOKEN"
	}
	return string(kind) + ":api.github.com"
}

func targetProblem(kind DoorKind, target string) string {
	switch kind {
	case DoorFilesRead, DoorFilesWrite:
		return folderProblem(target)
	case DoorHTTP, DoorNetConnect:
		if target == AnyTarget || literalIP(target) {
			return ""
		}
		if problem := mappedProblem(kind, target); problem != "" {
			return problem
		}
		host, subdomains := strings.CutPrefix(target, "*.")
		if problem := hostProblem(host); problem != "" {
			return problem
		}
		if subdomains && endsInNumber(host) {
			return "* stands for the subdomains of a name, and no name ends in a number; name each IP address"
		}
		return ""
	case DoorNetListen:
		if target == AnyTarget || literalIP(target) {
			return ""
		}
		if problem := mappedProblem(kind, target); problem != "" {
			return problem
		}
		return "net.listen takes only a literal IP address, such as 127.0.0.1 or [::1], or *: a name could lead to an address you didn't see"
	}
	if !envName(target) {
		return "an environment variable's name is letters, digits and _, not starting with a digit"
	}
	return ""
}

func folderProblem(folder string) string {
	rest := folder
	switch {
	case folder == ProjectFolder:
		return ""
	case folder == "~":
		return ""
	case strings.HasPrefix(folder, "~/"):
		rest = folder[1:]
	case !strings.HasPrefix(folder, "/"):
		return "a folder is {project}, ~/<path> or an absolute path"
	}
	if strings.ContainsFunc(folder, unicode.IsControl) {
		return "a folder can't hold a control character"
	}
	if strings.ContainsAny(rest, "*?[") {
		return "a folder can't hold a glob"
	}
	if slices.Contains(strings.Split(rest, "/"), "..") {
		return "a folder can't hold .."
	}
	if path.Clean(rest) != rest {
		return "write the folder without a trailing slash, . or a doubled slash"
	}
	return ""
}

func literalIP(target string) bool {
	if strings.HasPrefix(target, "[") && strings.HasSuffix(target, "]") {
		addr, err := netip.ParseAddr(target[1 : len(target)-1])
		return err == nil && addr.Is6() && !addr.Is4In6() && addr.Zone() == "" && addr.String() == target[1:len(target)-1]
	}
	addr, err := netip.ParseAddr(target)
	return err == nil && addr.Is4() && addr.String() == target
}

func mappedProblem(kind DoorKind, target string) string {
	inside, bracketed := strings.CutPrefix(target, "[")
	addr, err := netip.ParseAddr(strings.TrimSuffix(inside, "]"))
	if !bracketed || err != nil || !addr.Is4In6() || addr.Zone() != "" {
		return ""
	}
	plain := addr.Unmap().String()
	return "this is the IPv4 address " + plain + " in its IPv6 form, which matches nothing; write " + string(kind) + ":" + plain
}

func endsInNumber(host string) bool {
	last := host[strings.LastIndexByte(host, '.')+1:]
	digits, hex := strings.CutPrefix(last, "0x")
	return !strings.ContainsFunc(digits, func(r rune) bool {
		return (r < '0' || r > '9') && (!hex || r < 'a' || r > 'f')
	})
}

func hostProblem(host string) string {
	if host == "" || len(host) > maxDoorHostLength {
		return fmt.Sprintf("a host name is 1 to %d characters", maxDoorHostLength)
	}
	for _, r := range host {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '.' {
			return "a host is a lowercase name of letters, digits, - and ., or a literal IP address, with no scheme, port or path"
		}
	}
	for label := range strings.SplitSeq(host, ".") {
		if label == "" {
			return "a host name has no empty part, and no trailing dot"
		}
		if len(label) > maxDoorLabelLength {
			return fmt.Sprintf("each part of a host name is at most %d characters", maxDoorLabelLength)
		}
	}
	return ""
}

func envName(name string) bool {
	for i, r := range name {
		letter := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if !letter && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return name != ""
}

func ParseDoors(texts []string) ([]Door, error) {
	doors := make([]Door, 0, len(texts))
	for _, text := range texts {
		door, err := ParseDoor(text)
		if err != nil {
			return nil, err
		}
		if slices.Contains(doors, door) {
			return nil, fmt.Errorf("%s is named twice", door)
		}
		doors = append(doors, door)
	}
	return doors, nil
}

func UngrantedDoors(declared, granted []Door) []Door {
	var missing []Door
	for _, d := range declared {
		if !slices.Contains(granted, d) {
			missing = append(missing, d)
		}
	}
	return missing
}
