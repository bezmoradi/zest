package domain

import "strings"

type lineEndMode int

const (
	convertsInPlace lineEndMode = iota
	convertsInPairs
	convertsToScreen
)

var (
	lineEnders   = []string{"dos2unix", "mac2unix", "unix2dos", "unix2mac"}
	lineEndModes = map[string]lineEndMode{
		"-n": convertsInPairs, "--newfile": convertsInPairs,
		"-o": convertsInPlace, "--oldfile": convertsInPlace,
		"-O": convertsToScreen, "--to-stdout": convertsToScreen,
	}
	lineEndValues = map[string]bool{"-c": true, "--convmode": true, "-D": true, "--display-enc": true}
)

func converted(args []string) []string {
	var out []string
	mode, source, onlyFiles := convertsInPlace, "", false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !onlyFiles && len(arg) > 1 && arg[0] == '-' {
			next, changes := lineEndModes[arg]
			switch {
			case arg == "--":
				onlyFiles = true
			case changes:
				mode = next
			case lineEndValues[arg]:
				i++
			case strings.HasPrefix(arg, "--info"), strings.HasPrefix(arg, "-i") && arg != "-iso":
				return nil
			}
			continue
		}
		switch {
		case mode == convertsInPlace:
			out = append(out, arg)
		case mode == convertsInPairs && source == "":
			source = arg
		case mode == convertsInPairs:
			out, source = append(out, arg), ""
		}
	}
	if source != "" {
		out = append(out, source)
	}
	return out
}
