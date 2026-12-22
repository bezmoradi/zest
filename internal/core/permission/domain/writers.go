package domain

import (
	"path/filepath"
	"slices"
	"strings"
)

func inPlace(name string, args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return shortFlag(a, 'i') || name == "sed" && (a == "--in-place" || strings.HasPrefix(a, "--in-place="))
	})
}

func deletedBy(name string, args []string) ([]string, bool) {
	switch name {
	case "mv":
		return moveSources(args), true
	case "rsync":
		ops := operands(args)
		sources := slices.Contains(args, "--remove-source-files")
		extras := slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--delete") })
		if len(ops) < 2 {
			return nil, sources || extras
		}
		var out []string
		if sources {
			out = append(out, ops[:len(ops)-1]...)
		}
		if extras {
			out = append(out, ops[len(ops)-1])
		}
		return out, sources || extras
	}
	return nil, false
}

func moveSources(args []string) []string {
	ops := operands(args)
	if slices.ContainsFunc(args, func(a string) bool { return a == "-t" || strings.HasPrefix(a, "--target-directory=") }) {
		_, sources := targetFolder(args, ops)
		return sources
	}
	if len(ops) < 2 {
		return nil
	}
	return ops[:len(ops)-1]
}

func targetFolder(args, ops []string) (string, []string) {
	folder := ""
	for i, a := range args {
		switch {
		case a == "-t" && i+1 < len(args):
			folder = args[i+1]
		case strings.HasPrefix(a, "--target-directory="):
			folder = strings.TrimPrefix(a, "--target-directory=")
		}
	}
	if folder == "" {
		if len(ops) < 2 {
			return "", nil
		}
		return ops[len(ops)-1], ops[:len(ops)-1]
	}
	return folder, slices.DeleteFunc(slices.Clone(ops), func(a string) bool { return a == folder })
}

func writeTargets(name string, args []string) []string {
	ops := operands(args)
	switch name {
	case "tee":
		return ops
	case "truncate":
		return valueOperands(args, "-s", "-r")
	case "sed", "perl":
		if inPlace(name, args) {
			return ops
		}
		return nil
	case "install":
		if slices.ContainsFunc(args, func(a string) bool { return a == "--directory" || shortFlag(a, 'd') }) {
			return ops
		}
	}
	folder, sources := targetFolder(args, ops)
	if folder == "" {
		return nil
	}
	targets := []string{folder}
	if Unread(folder) {
		return targets
	}
	for _, src := range sources {
		if !Unread(src) {
			targets = append(targets, filepath.Join(folder, filepath.Base(src)))
		}
	}
	return targets
}

func valueOperands(args []string, valueFlags ...string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return append(out, args[i+1:]...)
		case slices.Contains(valueFlags, a):
			i++
		case len(a) > 1 && a[0] == '-':
		default:
			out = append(out, a)
		}
	}
	return out
}
