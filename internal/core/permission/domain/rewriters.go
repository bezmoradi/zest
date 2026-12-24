package domain

import (
	"slices"
	"strings"
)

type rewriter struct {
	when   []string
	spares []string
	checks []string
}

var (
	compressorSpares = []string{"-c", "--stdout", "--to-stdout", "-k", "--keep"}
	compressorChecks = []string{"-l", "--list", "-t", "--test"}
	compressorModes  = []string{"-d", "--decompress", "--uncompress", "-z", "--compress"}
	lineEndSpares    = []string{"-i", "--info", "-n", "--newfile"}

	vims       = []string{"nvim", "vi", "vim"}
	vimOptions = options{
		short: table(map[option][]byte{optValue: []byte("TiqtuwW"), optCode: []byte("Scs")}),
		long:  table(map[option][]string{optCode: {"cmd"}, optValue: {"listen", "log", "servername", "startuptime"}}),
		exact: true,
	}

	rewriters = map[string]rewriter{
		"autopep8":     {when: []string{"-i", "--in-place"}},
		"awk":          {when: []string{"inplace"}},
		"black":        {spares: []string{"--check", "--diff"}},
		"bunzip2":      {spares: compressorSpares, checks: compressorChecks},
		"bzip2":        {spares: compressorSpares, checks: compressorChecks},
		"clang-format": {when: []string{"-i"}},
		"dos2unix":     {spares: lineEndSpares},
		"ed":           {},
		"ex":           {},
		"gunzip":       {spares: compressorSpares, checks: compressorChecks},
		"gzip":         {spares: compressorSpares, checks: compressorChecks},
		"isort":        {spares: []string{"-c", "--check", "--check-only", "--diff"}},
		"mac2unix":     {spares: lineEndSpares},
		"ruff":         {when: []string{"format", "--fix"}, spares: []string{"--check", "--diff"}},
		"shfmt":        {when: []string{"-w", "--write"}},
		"sponge":       {},
		"unix2dos":     {spares: lineEndSpares},
		"unix2mac":     {spares: lineEndSpares},
		"unxz":         {spares: compressorSpares, checks: compressorChecks},
		"xz":           {spares: compressorSpares, checks: compressorChecks},
		"yapf":         {when: []string{"-i", "--in-place"}},
	}
)

func rewritten(name string, args []string) (files []string, rewrites bool) {
	if slices.Contains(vims, name) {
		return editedByVim(args)
	}
	r, known := rewriters[name]
	if !known {
		return nil, false
	}
	if slices.ContainsFunc(args, r.spared) || slices.ContainsFunc(args, r.checked) && !slices.ContainsFunc(args, setsMode) || len(r.when) > 0 && !slices.ContainsFunc(args, func(arg string) bool { return slices.Contains(r.when, arg) }) {
		return nil, true
	}
	return operands(args), true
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
	return givesOne(arg, r.spares)
}

func (r rewriter) checked(arg string) bool {
	return givesOne(arg, r.checks)
}

func setsMode(arg string) bool {
	return givesOne(arg, compressorModes) || slices.ContainsFunc(compressorModes, func(option string) bool { return shortened(arg, option) })
}

func givesOne(arg string, options []string) bool {
	return slices.ContainsFunc(options, func(option string) bool {
		return arg == option || option[1] != '-' && shortFlag(arg, option[1], "")
	})
}
