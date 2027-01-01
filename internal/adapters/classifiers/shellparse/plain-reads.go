package shellparse

import (
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	waitCommand   = "wait"
	commandStarts = "`"
	assignStarts  = " \t\n;&|(){}`=,!"
	bracedEnds    = "}%#"
	longestBefore = 32
	longestAfter  = 64
)

var (
	quotesOut     = strings.NewReplacer("\\\n", "", `"`, "", "'", "", `\`, "")
	lastStarted   = []string{"$!", `"$!"`}
	optionBefore  = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])-[A-Za-z]+$`)
	assignAfter   = regexp.MustCompile(`^(?:\[[^\]=]*\])?(?:\+\+|--|(?:<<|>>|[-+*/%&^|])?=(?:[^=]|$))`)
	stepBefore    = regexp.MustCompile(`[=,(](?:\+\+|--)$`)
	hiddenCommand = regexp.MustCompile("[A-Za-z_][A-Za-z0-9_]*\\[[^\\]]*(?:\\$\\(|`)")
)

type mention struct {
	before string
	after  string
}

func (w *walker) mentions(name string, visit func(m mention) bool) {
	for at := 0; ; {
		found := strings.Index(w.bare[at:], name)
		if found < 0 || !w.effort.Spend(1+found/bytesPerStep) {
			return
		}
		start := at + found
		at = start + len(name)
		if at < len(w.bare) && isName(w.bare[at]) {
			continue
		}
		if !visit(mention{before: w.bare[max(0, start-longestBefore):start], after: w.bare[at:min(len(w.bare), at+longestAfter)]}) {
			return
		}
	}
}

func isName(letter byte) bool {
	return letter == '_' || letter >= '0' && letter <= '9' || letter >= 'a' && letter <= 'z' || letter >= 'A' && letter <= 'Z'
}

func (w *walker) remembers(known map[string]bool, name string, look func(name string) bool) bool {
	answer, looked := known[name]
	if !looked {
		answer = look(name)
		known[name] = answer
	}
	return answer
}

func (w *walker) onlyRead(name string) bool {
	return w.remembers(w.readOnly, name, w.looksOnlyRead)
}

func (w *walker) looksOnlyRead(name string) bool {
	only := true
	w.mentions(name, func(m mention) bool {
		switch {
		case strings.HasSuffix(m.before, "$"):
		case strings.HasSuffix(m.before, "${"):
			only = m.after != "" && strings.IndexByte(bracedEnds, m.after[0]) >= 0
		case m.before != "" && isName(m.before[len(m.before)-1]):
			only = !optionBefore.MatchString(m.before)
		default:
			only = false
		}
		return only
	})
	return only && !w.effort.Spent()
}

func (w *walker) assignedOnce(name string) bool {
	return w.remembers(w.oneSetting, name, w.looksAssignedOnce)
}

func (w *walker) looksAssignedOnce(name string) bool {
	times := 0
	w.mentions(name, func(m mention) bool {
		starts := m.before == "" || strings.IndexByte(assignStarts, m.before[len(m.before)-1]) >= 0 && !strings.HasSuffix(m.before, "${")
		if starts && assignAfter.MatchString(m.after) || stepBefore.MatchString(m.before) {
			times++
		}
		return times < 2
	})
	return times == 1 && !w.effort.Spent()
}

func (w *walker) setOnce(name string) bool {
	return w.steady(name) && w.assignedOnce(name)
}

func (w *walker) startedLast(words []string, args []*syntax.Word) []string {
	out := slices.Clone(words)
	for i, arg := range args {
		name, reads := strings.CutPrefix(strings.Trim(quotesOut.Replace(w.written(arg)), "{}"), "$")
		name = strings.Trim(name, "{}")
		if !reads || !w.sought[name] || !w.setOnce(name) {
			continue
		}
		if known, set := w.plain[name]; set && known.value == domain.LastStarted {
			out[i] = domain.LastStarted
		} else if !set && w.passes == 1 {
			out[i], w.learned = domain.LastStarted, true
		}
	}
	return out
}

func (w *walker) expandsAssigned(a *syntax.Assign) {
	if a.Value == nil {
		return
	}
	before := ""
	if a.Append {
		before = a.Name.Value
	}
	w.expandsHeld(a.Name.Value + "=" + before + w.value(a.Value))
}

func (w *walker) expandsHeld(text string) {
	if w.evaluating || strings.HasPrefix(text, tracePrompt+"=") {
		w.expandsLater(text)
		return
	}
	w.heldBack = w.heldBack || hiddenCommand.MatchString(text)
}

func (w *walker) expandsLater(text string) {
	runs := hiddenCommand.MatchString(text)
	if strings.HasPrefix(text, tracePrompt+"=") {
		runs = strings.Contains(text, "$(") || strings.Contains(text, commandStarts)
	}
	if runs && !domain.Unread(text) {
		w.nested(domain.ExpandedText(text), func(file *syntax.File) { w.stmts(file.Stmts, w.input()) })
	}
}
