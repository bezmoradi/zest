package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	ReadOnly  = "read-only"
	Autopilot = "autopilot"
	NoLimits  = "no-limits"
)

const (
	maxLinesAbove = 3
	maxLinesBelow = 3
)

type Side string

const (
	Left   Side = "left"
	Center Side = "center"
	Right  Side = "right"
)

type Step struct {
	Item  string
	Form  string
	Share int
}

type Line struct {
	Left     []string
	Center   []string
	Right    []string
	Rule     bool
	GivesWay []Step
}

type Wish struct {
	Above    []Line
	Below    []Line
	LowAbove []Step
	LowBelow []Step
	Hidden   []string
	Reports  []ReportRows
}

type Rows struct {
	Above []Line
	Below []Line
}

type Layout struct {
	Rows     Rows
	Low      Rows
	Hidden   []string
	Unplaced []string
	Reports  []ReportRows
}

func (l Line) Names() []string {
	return slices.Concat(l.Left, l.Center, l.Right)
}

func (l *Line) side(s Side) *[]string {
	switch s {
	case Left:
		return &l.Left
	case Right:
		return &l.Right
	}
	return &l.Center
}

func (l Layout) Hides(item string, asks bool) bool {
	return !asks && slices.Contains(l.Hidden, item)
}

func (l Layout) WithModes(at Side) Layout {
	l.Rows.Above, l.Low.Above = withModes(l.Rows.Above, at), withModes(l.Low.Above, at)
	return l
}

func withModes(above []Line, at Side) []Line {
	lines := slices.Clone(above)
	names := lines[len(lines)-1].side(at)
	*names = slices.Concat([]string{ReadOnly}, *names, []string{Autopilot})
	return lines
}

func Arrange(wish, standard Wish, items []Item) (Layout, error) {
	named, err := wish.named(items)
	if err != nil {
		return Layout{}, err
	}
	above, below := wish.Above, wish.Below
	if above == nil {
		above = without(standard.Above, named)
	}
	if below == nil {
		below = without(standard.Below, named)
	}
	reports, err := arrangeReports(wish.Reports, wish.Hidden)
	if err != nil {
		return Layout{}, err
	}
	layout := Layout{Reports: reports, Rows: Rows{Above: slices.Clone(above), Below: slices.Clone(below)}, Hidden: wish.Hidden}
	for _, item := range items {
		if named[item.Name] != "" || stands(layout.Rows, item.Name) {
			continue
		}
		if !layout.Rows.putAsIn(standard, item.Name) {
			return Layout{}, fmt.Errorf("%q has no place", item.Name)
		}
		layout.Unplaced = append(layout.Unplaced, item.Name)
	}
	if layout.Low.Above, err = settle("above", layout.Rows.Above, lowOrder(wish.LowAbove, wish.Above, standard.LowAbove, named), items); err != nil {
		return Layout{}, err
	}
	if layout.Low.Below, err = settle("below", layout.Rows.Below, lowOrder(wish.LowBelow, wish.Below, standard.LowBelow, named), items); err != nil {
		return Layout{}, err
	}
	return layout, nil
}

func (w Wish) named(items []Item) (map[string]string, error) {
	switch {
	case w.Above != nil && len(w.Above) == 0:
		return nil, errors.New("above needs a line: the one right above the input shows read-only and autopilot on")
	case len(w.Above) > maxLinesAbove:
		return nil, fmt.Errorf("above has %d lines, and at most %d fit above the input", len(w.Above), maxLinesAbove)
	case len(w.Below) > maxLinesBelow:
		return nil, fmt.Errorf("below has %d lines, and at most %d fit below the input", len(w.Below), maxLinesBelow)
	}
	named := map[string]string{}
	name := func(where string, names []string) error {
		for _, item := range names {
			if err := checkName(item); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			if before := named[item]; before != "" {
				return fmt.Errorf("%q is named twice: in %s and in %s", item, before, where)
			}
			named[item] = where
		}
		return nil
	}
	for at, line := range w.Above {
		if err := name(lineName("above", at), line.Names()); err != nil {
			return nil, err
		}
	}
	for at, line := range w.Below {
		if err := name(lineName("below", at), line.Names()); err != nil {
			return nil, err
		}
	}
	for _, hidden := range w.Hidden {
		if slices.Contains(hideable(), hidden) {
			if named[hidden] != "" {
				return nil, fmt.Errorf("%q is named twice in hidden", hidden)
			}
			named[hidden] = "hidden"
			continue
		}
		if err := checkHidden(hidden, items); err != nil {
			return nil, fmt.Errorf("hidden: %w", err)
		}
		if err := name("hidden", []string{hidden}); err != nil {
			return nil, err
		}
	}
	return named, nil
}

func lineName(where string, at int) string {
	return fmt.Sprintf("%s, line %d", where, at+1)
}

func checkHidden(name string, items []Item) error {
	if err := checkReserved(name); err != nil {
		return err
	}
	report, row, isRow := strings.Cut(name, ".")
	switch {
	case isRow:
		return errNoRow(report, row)
	case !nameable(name):
		return fmt.Errorf("nothing a theme can hide is called %q; it can hide %s", name, listed(slices.Concat(ItemNames(items), hideable())))
	}
	return nil
}

func checkName(name string) error {
	if err := checkReserved(name); err != nil {
		return err
	}
	if !nameable(name) {
		return fmt.Errorf("no item is called %q; a name is %s, with an extension's name and a / in front for an item of its own", name, otherNameShape)
	}
	return nil
}

func checkReserved(name string) error {
	switch {
	case saysHowFree(name):
		return fmt.Errorf("%q can't stand in a theme, since it says how freely Zest may act; ui.modes_place in config.toml moves it", name)
	case slices.Contains(fixedReports(), name):
		return errNoRow(name, "")
	}
	return nil
}

func saysHowFree(name string) bool {
	return slices.Contains([]string{ReadOnly, Autopilot, NoLimits, "autopilot on", "no limits", "autopilot on, no limits"}, strings.ToLower(strings.TrimLeft(name, ", ")))
}

func ItemNames(items []Item) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.Name)
	}
	return names
}

func checkForm(step Step, items []Item) error {
	if step.Form == "" {
		return nil
	}
	own := slices.IndexFunc(items, func(i Item) bool { return i.Name == step.Item })
	if own < 0 {
		return nil
	}
	forms := items[own].Forms
	switch {
	case slices.Contains(forms, step.Form):
		return nil
	case len(forms) == 0:
		return fmt.Errorf("%q has no form %q: name it alone", step.Item, step.Form)
	}
	return fmt.Errorf("%q has no form %q; its forms are %s", step.Item, step.Form, strings.Join(forms, ", "))
}

func without(lines []Line, named map[string]string) []Line {
	left := make([]Line, 0, len(lines))
	elsewhere := func(name string) bool { return named[name] != "" }
	for _, line := range lines {
		for _, at := range []Side{Left, Center, Right} {
			names := line.side(at)
			*names = slices.DeleteFunc(slices.Clone(*names), elsewhere)
		}
		line.GivesWay = stepsWithout(line.GivesWay, named)
		left = append(left, line)
	}
	return left
}

func stepsWithout(steps []Step, named map[string]string) []Step {
	return slices.DeleteFunc(slices.Clone(steps), func(s Step) bool { return named[s.Item] != "" })
}

func stands(rows Rows, item string) bool {
	return slices.ContainsFunc(slices.Concat(rows.Above, rows.Below), func(l Line) bool { return slices.Contains(l.Names(), item) })
}

func (r *Rows) putAsIn(standard Wish, item string) bool {
	for at, line := range standard.Above {
		if side, found := line.sideOf(item); found {
			fromInput := len(standard.Above) - 1 - at
			r.Above = put(r.Above, max(len(r.Above)-1-fromInput, 0), side, item, line.Rule)
			return true
		}
	}
	for at, line := range standard.Below {
		if side, found := line.sideOf(item); found {
			r.Below = put(r.Below, min(at, max(len(r.Below)-1, 0)), side, item, line.Rule)
			return true
		}
	}
	return false
}

func (l Line) sideOf(item string) (Side, bool) {
	for _, at := range []Side{Left, Center, Right} {
		if slices.Contains(*l.side(at), item) {
			return at, true
		}
	}
	return "", false
}

func put(lines []Line, at int, side Side, item string, rule bool) []Line {
	if len(lines) == 0 {
		lines = []Line{{Rule: rule}}
	}
	names := lines[at].side(side)
	*names = append(slices.Clone(*names), item)
	return lines
}

func lowOrder(wished []Step, lines []Line, standard []Step, named map[string]string) []Step {
	switch {
	case wished != nil:
		return wished
	case lines == nil:
		return stepsWithout(standard, named)
	}
	return nil
}

func settle(where string, lines []Line, low []Step, items []Item) ([]Line, error) {
	var joined Line
	for at := range lines {
		order, err := lines[at].orderOf(lines[at].GivesWay, items)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", lineName(where, at), err)
		}
		lines[at].GivesWay = order
		joined.Left = append(joined.Left, lines[at].Left...)
		joined.Center = append(joined.Center, lines[at].Center...)
		joined.Right = append(joined.Right, lines[at].Right...)
		joined.GivesWay = append(joined.GivesWay, order...)
		joined.Rule = joined.Rule || lines[at].Rule
	}
	if low != nil {
		joined.GivesWay = low
	}
	order, err := joined.orderOf(joined.GivesWay, items)
	if err != nil {
		return nil, fmt.Errorf("low_window, %s: %w", where, err)
	}
	joined.GivesWay = order
	if len(lines) == 0 {
		return nil, nil
	}
	return []Line{joined}, nil
}

func (l Line) orderOf(steps []Step, items []Item) ([]Step, error) {
	names := l.Names()
	order := slices.Clone(steps)
	for at, step := range steps {
		if err := checkName(step.Item); err != nil {
			return nil, err
		}
		if !slices.Contains(names, step.Item) {
			return nil, fmt.Errorf("%q gives way in a line that doesn't have it", step.Item)
		}
		if err := checkForm(step, items); err != nil {
			return nil, err
		}
		if slices.Contains(steps[:at], step) {
			return nil, fmt.Errorf("%q gives way twice", step.Item)
		}
	}
	for _, name := range slices.Backward(names) {
		if !slices.Contains(order, Step{Item: name}) {
			order = append(order, Step{Item: name})
		}
	}
	return order, nil
}

func CheckRow(row Line, items []Item) error {
	names := row.Names()
	for _, name := range names {
		if !slices.Contains([]string{ReadOnly, Autopilot}, name) && !slices.ContainsFunc(items, func(i Item) bool { return i.Name == name }) {
			return fmt.Errorf("the row under a screen names %q, which is no item", name)
		}
	}
	for _, step := range row.GivesWay {
		if !slices.Contains(names, step.Item) {
			return fmt.Errorf("%q gives way in the row under a screen, which doesn't have it", step.Item)
		}
	}
	for _, mode := range []string{ReadOnly, Autopilot} {
		if !slices.Contains(names, mode) || slices.Contains(row.GivesWay, Step{Item: mode}) {
			return fmt.Errorf("%q must always stand in the row under a screen: it says how freely Zest may act", mode)
		}
	}
	return nil
}
