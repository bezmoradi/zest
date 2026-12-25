package domain

import (
	"slices"
	"strings"
)

type rewriter struct {
	when   []string
	spares []string
	report options
}

var (
	vims       = []string{"nvim", "vi", "vim"}
	vimOptions = options{
		short: table(map[option][]byte{optValue: []byte("TiqtuwW"), optCode: []byte("Scs")}),
		long:  table(map[option][]string{optCode: {"cmd"}, optValue: {"listen", "log", "servername", "startuptime"}}),
		exact: true,
	}

	ruffReport = options{
		short: table(map[option][]byte{optTarget: []byte("o")}),
		long:  table(map[option][]string{optTarget: {"output-file"}}),
		exact: true,
	}

	rewriters = map[string]rewriter{
		"autopep8":     {when: []string{"-i", "--in-place"}},
		"awk":          {when: []string{"inplace"}},
		"black":        {spares: []string{"--check", "--diff"}},
		"clang-format": {when: []string{"-i"}},
		"ed":           {},
		"ex":           {},
		"isort":        {spares: []string{"-c", "--check", "--check-only", "--diff"}},
		"ruff":         {when: []string{"format", "--fix"}, spares: []string{"--check", "--diff"}, report: ruffReport},
		"shfmt":        {when: []string{"-w", "--write"}},
		"sponge":       {},
		"yapf":         {when: []string{"-i", "--in-place"}},
	}
)

func rewritesFiles(name string) bool {
	_, rewrites := rewritten(name, nil)
	return rewrites
}

func rewritten(name string, args []string) (files []string, rewrites bool) {
	if slices.Contains(vims, name) {
		return editedByVim(args)
	}
	if slices.Contains(lineEnders, name) {
		return converted(args), true
	}
	if c, packs := compressors[name]; packs {
		return c.writes(args), true
	}
	r, known := rewriters[name]
	if !known {
		return nil, false
	}
	reports := r.report.joinedArguments(args).values(optTarget)
	if slices.ContainsFunc(args, r.spared) || len(r.when) > 0 && !slices.ContainsFunc(args, func(arg string) bool { return slices.Contains(r.when, arg) }) {
		return reports, true
	}
	return append(operands(args), reports...), true
}

func editedByVim(args []string) (files []string, edits bool) {
	var words []string
	commands, silent := false, false
	for _, arg := range args {
		if after, given := strings.CutPrefix(opening(arg), "+"); given {
			commands = commands || strings.Trim(after, "0123456789") != "" && after[0] != '/'
			continue
		}
		if len(arg) > 1 && arg[0] == '-' && strings.Trim(arg[1:], "Ees") == "" && (silent || arg != "-s") {
			commands, silent = true, true
			continue
		}
		words = append(words, arg)
	}
	given := vimOptions.arguments(words)
	if !commands && !given.has(optCode) {
		return nil, true
	}
	return given.operands, true
}

func (r rewriter) spared(arg string) bool {
	return slices.ContainsFunc(r.spares, func(option string) bool {
		return arg == option || option[1] != '-' && shortFlag(arg, option[1], "")
	})
}
