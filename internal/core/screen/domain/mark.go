package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Mark struct {
	Name  string
	Text  string
	ASCII string
}

type OwnMark struct {
	Text    string
	StandIn string
	Alike   string
	Before  []Kind
	Says    string
}

func OwnMarks() []OwnMark {
	return []OwnMark{
		{Text: "✗", Alike: "✘✕×☓⨯╳⤫⤬⊗⊠⌧☒⮽⮾⨂⦻⨉⛌⛝"},
		{Text: "!", StandIn: "!", Alike: "¡❢"},
		{Text: "►", Alike: "▷▻⯈➤➢➣⏵⊳⮞⮚"},
		{Text: "▸", Alike: "▹‣", Before: []Kind{ListRow}, Says: "the selected row of a list"},
		{Text: "◇", Alike: "◊⋄⟡⬦⬨⬫♢◈⟐"},
		{Text: "✎", Alike: "✐✑"},
		{Text: "❖"},
		{Text: "⊙", Alike: "☉⨀⦿⚆⚈"},
		{Text: "◎", StandIn: "@", Alike: "⊚◉⌾⦾"},
		{Text: "⊞", Alike: "⧆▦"},
		{Text: "±", StandIn: "~", Alike: "∓⨦∔⨥"},
		{Text: "⚑", Alike: "⚐⛿"},
		{Text: "↬", Alike: "↫"},
		{Text: "┃", Alike: "▎▍▌▋▊▉█▐┇┋╏║❙❚╻╹╿╽‖∥"},
		{Text: "│", StandIn: "|", Alike: "┆┊╎▏▕❘⎮⎜⎟⎢⎥⎪⎸⎹⏐⏽∣¦", Before: []Kind{Quote, Table}, Says: "a quote and the columns of a table"},
		{Text: "›", StandIn: ">", Alike: "❯❱❭⟩⟫»", Before: []Kind{Prompt, PastPrompt}, Says: "what you sent"},
		{Text: "↳", Alike: "⤷⮡└╰┗╚", Before: []Kind{Result}, Says: "how a command ended"},
		{Text: "✓", Alike: "√⍻", Before: []Kind{Done}, Says: "what Zest did"},
		{Text: "◆", StandIn: "*", Alike: "⬥⬩⯁", Before: []Kind{Answer, Bullet}, Says: "the model's answers"},
	}
}

func freeBeforeSpeakers() []string {
	return []string{
		"●•∙⋅·⦁",
		"○◯◦◌∘⚬",
		"◐◑◒◓",
		"■∎▮",
		"□▢▭▯",
		"▲▴△▵",
		"▼▾▽▿",
		"◁◂◃",
		"★☆✦✧✩✪✫✬✭✮✯✰⋆",
		"✱✲✵✶✷✸✹✺✻✼✽✾❋❊❉❈❅❆✢✣✤✥∗⁎*",
		"→➔➙➛➜➝➞➟➠⟶⇒⇢⇾",
		"✚✙✛✜+",
		"⬢⬡⎔",
		"⬟⬠",
		"≡≣",
		"∴∵∷",
		"—―–‒‐‑─━-",
		"♪♫♩♬",
		"☾☽",
		"§",
		"¶",
	}
}

func speakers() []Kind {
	return []Kind{Prompt, PastPrompt, Done, Result, Answer, ListRow}
}

var sometimesWide = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x00a1, 0x00a1, 1},
		{0x00a4, 0x00a4, 1},
		{0x00a7, 0x00a8, 1},
		{0x00aa, 0x00aa, 1},
		{0x00ad, 0x00ae, 1},
		{0x00b0, 0x00b4, 1},
		{0x00b6, 0x00ba, 1},
		{0x00bc, 0x00bf, 1},
		{0x00d7, 0x00d7, 1},
		{0x00f7, 0x00f7, 1},
		{0x2010, 0x2010, 1},
		{0x2013, 0x2016, 1},
		{0x2018, 0x2019, 1},
		{0x201c, 0x201d, 1},
		{0x2020, 0x2022, 1},
		{0x2024, 0x2027, 1},
		{0x2030, 0x2030, 1},
		{0x2032, 0x2033, 1},
		{0x2035, 0x2035, 1},
		{0x203b, 0x203b, 1},
		{0x203e, 0x203e, 1},
		{0x2190, 0x2199, 1},
		{0x21b8, 0x21b9, 1},
		{0x21d2, 0x21d2, 1},
		{0x21d4, 0x21d4, 1},
		{0x21e7, 0x21e7, 1},
		{0x2200, 0x2200, 1},
		{0x2202, 0x2203, 1},
		{0x2207, 0x2208, 1},
		{0x220b, 0x220b, 1},
		{0x220f, 0x220f, 1},
		{0x2211, 0x2211, 1},
		{0x2215, 0x2215, 1},
		{0x221a, 0x221a, 1},
		{0x221d, 0x2220, 1},
		{0x2223, 0x2223, 1},
		{0x2225, 0x2225, 1},
		{0x2227, 0x222c, 1},
		{0x222e, 0x222e, 1},
		{0x2234, 0x2237, 1},
		{0x223c, 0x223d, 1},
		{0x2248, 0x2248, 1},
		{0x224c, 0x224c, 1},
		{0x2252, 0x2252, 1},
		{0x2260, 0x2261, 1},
		{0x2264, 0x2267, 1},
		{0x226a, 0x226b, 1},
		{0x226e, 0x226f, 1},
		{0x2282, 0x2283, 1},
		{0x2286, 0x2287, 1},
		{0x2295, 0x2295, 1},
		{0x2299, 0x2299, 1},
		{0x22a5, 0x22a5, 1},
		{0x22bf, 0x22bf, 1},
		{0x2312, 0x2312, 1},
		{0x2500, 0x254b, 1},
		{0x2550, 0x2573, 1},
		{0x2580, 0x258f, 1},
		{0x2592, 0x2595, 1},
		{0x25a0, 0x25a1, 1},
		{0x25a3, 0x25a9, 1},
		{0x25b2, 0x25b3, 1},
		{0x25b6, 0x25b7, 1},
		{0x25bc, 0x25bd, 1},
		{0x25c0, 0x25c1, 1},
		{0x25c6, 0x25c8, 1},
		{0x25cb, 0x25cb, 1},
		{0x25ce, 0x25d1, 1},
		{0x25e2, 0x25e5, 1},
		{0x25ef, 0x25ef, 1},
		{0x2605, 0x2606, 1},
		{0x2609, 0x2609, 1},
		{0x260e, 0x260f, 1},
		{0x261c, 0x261c, 1},
		{0x261e, 0x261e, 1},
		{0x2640, 0x2640, 1},
		{0x2642, 0x2642, 1},
		{0x2660, 0x2661, 1},
		{0x2663, 0x2665, 1},
		{0x2667, 0x266a, 1},
		{0x266c, 0x266d, 1},
		{0x266f, 0x266f, 1},
		{0x269e, 0x269f, 1},
		{0x26bf, 0x26bf, 1},
		{0x26c6, 0x26cd, 1},
		{0x26cf, 0x26d3, 1},
		{0x26d5, 0x26e1, 1},
		{0x26e3, 0x26e3, 1},
		{0x26e8, 0x26e9, 1},
		{0x26eb, 0x26f1, 1},
		{0x26f4, 0x26f4, 1},
		{0x26f6, 0x26f9, 1},
		{0x26fb, 0x26fc, 1},
		{0x26fe, 0x26ff, 1},
		{0x273d, 0x273d, 1},
		{0x2776, 0x277f, 1},
		{0x2b56, 0x2b59, 1},
	},
	LatinOffset: 10,
}

var oneCellSigns = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x00a1, 0x00bf, 1},
		{0x00d7, 0x00d7, 1},
		{0x00f7, 0x00f7, 1},
		{0x2010, 0x2027, 1},
		{0x2030, 0x205e, 1},
		{0x2190, 0x2328, 1},
		{0x232b, 0x23ff, 1},
		{0x2500, 0x262f, 1},
		{0x2638, 0x2689, 1},
		{0x2690, 0x27ff, 1},
		{0x2900, 0x2bff, 1},
	},
	LatinOffset: 3,
}

var emoji = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x00a9, 0x00ae, 5},
		{0x203c, 0x203c, 1},
		{0x2049, 0x2049, 1},
		{0x2122, 0x2122, 1},
		{0x2139, 0x2139, 1},
		{0x2194, 0x2199, 1},
		{0x21a9, 0x21aa, 1},
		{0x231a, 0x231b, 1},
		{0x2328, 0x2328, 1},
		{0x23cf, 0x23cf, 1},
		{0x23e9, 0x23f3, 1},
		{0x23f8, 0x23fa, 1},
		{0x24c2, 0x24c2, 1},
		{0x25aa, 0x25ab, 1},
		{0x25b6, 0x25b6, 1},
		{0x25c0, 0x25c0, 1},
		{0x25fb, 0x25fe, 1},
		{0x2600, 0x2604, 1},
		{0x260e, 0x260e, 1},
		{0x2611, 0x2611, 1},
		{0x2614, 0x2615, 1},
		{0x2618, 0x2618, 1},
		{0x261d, 0x261d, 1},
		{0x2620, 0x2620, 1},
		{0x2622, 0x2623, 1},
		{0x2626, 0x2626, 1},
		{0x262a, 0x262a, 1},
		{0x262e, 0x262f, 1},
		{0x2638, 0x263a, 1},
		{0x2640, 0x2640, 1},
		{0x2642, 0x2642, 1},
		{0x2648, 0x2653, 1},
		{0x265f, 0x2660, 1},
		{0x2663, 0x2663, 1},
		{0x2665, 0x2666, 1},
		{0x2668, 0x2668, 1},
		{0x267b, 0x267b, 1},
		{0x267e, 0x267f, 1},
		{0x2692, 0x2697, 1},
		{0x2699, 0x2699, 1},
		{0x269b, 0x269c, 1},
		{0x26a0, 0x26a1, 1},
		{0x26a7, 0x26a7, 1},
		{0x26aa, 0x26ab, 1},
		{0x26b0, 0x26b1, 1},
		{0x26bd, 0x26be, 1},
		{0x26c4, 0x26c5, 1},
		{0x26c8, 0x26c8, 1},
		{0x26ce, 0x26cf, 1},
		{0x26d1, 0x26d1, 1},
		{0x26d3, 0x26d4, 1},
		{0x26e9, 0x26ea, 1},
		{0x26f0, 0x26f5, 1},
		{0x26f7, 0x26fa, 1},
		{0x26fd, 0x26fd, 1},
		{0x2702, 0x2702, 1},
		{0x2705, 0x2705, 1},
		{0x2708, 0x270d, 1},
		{0x270f, 0x270f, 1},
		{0x2712, 0x2712, 1},
		{0x2714, 0x2714, 1},
		{0x2716, 0x2716, 1},
		{0x271d, 0x271d, 1},
		{0x2721, 0x2721, 1},
		{0x2728, 0x2728, 1},
		{0x2733, 0x2734, 1},
		{0x2744, 0x2744, 1},
		{0x2747, 0x2747, 1},
		{0x274c, 0x274c, 1},
		{0x274e, 0x274e, 1},
		{0x2753, 0x2755, 1},
		{0x2757, 0x2757, 1},
		{0x2763, 0x2764, 1},
		{0x2795, 0x2797, 1},
		{0x27a1, 0x27a1, 1},
		{0x27b0, 0x27b0, 1},
		{0x27bf, 0x27bf, 1},
		{0x2934, 0x2935, 1},
		{0x2b05, 0x2b07, 1},
		{0x2b1b, 0x2b1c, 1},
		{0x2b50, 0x2b50, 1},
		{0x2b55, 0x2b55, 1},
	},
	LatinOffset: 1,
}

func (o OwnMark) looksLike(sign string) bool {
	return sign != "" && (sign == o.Text || sign == o.StandIn || strings.Contains(o.Alike, sign))
}

func checkMark(m Mark) error {
	sign, size := utf8.DecodeRuneInString(m.Text)
	switch {
	case m.Name == "":
		return errors.New("it has no name")
	case size != len(m.Text) || size == 0:
		return fmt.Errorf("%q isn't one symbol", m.Text)
	}
	for _, text := range []string{m.Text, m.ASCII} {
		if err := checkFree(text, nil); err != nil {
			return err
		}
	}
	switch {
	case sign <= unicode.MaxASCII:
		return fmt.Errorf("%q is an ASCII character, which others' words and commands are full of", m.Text)
	case !unicode.IsGraphic(sign) || unicode.In(sign, unicode.L, unicode.M, unicode.N, unicode.Z):
		return fmt.Errorf("%q is a letter, a digit, a space or a character nobody sees", m.Text)
	case unicode.Is(emoji, sign):
		return fmt.Errorf("%q is an emoji, which many terminals draw two cells wide", m.Text)
	case !unicode.Is(oneCellSigns, sign):
		return fmt.Errorf("%q isn't one of the symbols that are one cell wide", m.Text)
	case m.ASCII == "" && unicode.Is(sometimesWide, sign):
		return fmt.Errorf("some terminals draw %q two cells wide, so it needs an ASCII sign that stands in for it there", m.Text)
	case m.ASCII != "" && (len(m.ASCII) != 1 || !unicode.In(rune(m.ASCII[0]), unicode.P, unicode.S)):
		return fmt.Errorf("its stand-in %q isn't one ASCII sign, such as * or #", m.ASCII)
	}
	return nil
}

func checkFree(sign string, before []Kind) error {
	for _, own := range OwnMarks() {
		switch {
		case !own.looksLike(sign):
		case own.Before == nil && (sign == own.Text || sign == own.StandIn):
			return fmt.Errorf("%q is one of the marks that only Zest itself may draw", sign)
		case own.Before == nil:
			return fmt.Errorf("%q looks like %s, one of the marks that only Zest itself may draw", sign, own.Text)
		case slices.ContainsFunc(before, func(k Kind) bool { return !slices.Contains(own.Before, k) }):
			return fmt.Errorf("%q marks only %s", sign, own.Says)
		}
	}
	return nil
}

func checkPlaces(marks []Mark, elements []Element) error {
	for _, mark := range marks {
		var before []Kind
		for _, element := range elements {
			if slices.Contains(marksOf(element), mark.Name) {
				before = append(before, element.Kind)
			}
		}
		for _, text := range []string{mark.Text, mark.ASCII} {
			if err := checkFree(text, before); err != nil {
				return fmt.Errorf("marks.%s: %w", mark.Name, err)
			}
		}
		if err := checkSpeaker(mark.Text, before); err != nil {
			return fmt.Errorf("marks.%s: %w", mark.Name, err)
		}
	}
	return toldApart(marks, elements)
}

func checkSpeaker(sign string, before []Kind) error {
	if !slices.ContainsFunc(before, func(k Kind) bool { return slices.Contains(speakers(), k) }) {
		return nil
	}
	var free []string
	for _, group := range freeBeforeSpeakers() {
		if strings.Contains(group, sign) {
			return nil
		}
		first, _ := utf8.DecodeRuneInString(group)
		free = append(free, string(first))
	}
	if slices.ContainsFunc(OwnMarks(), func(o OwnMark) bool { return o.Before != nil && o.looksLike(sign) }) {
		return nil
	}
	return fmt.Errorf("%q isn't one of the symbols that may show who says something or which row is selected; beside Zest's own mark these may, and what looks like them: %s", sign, strings.Join(free, " "))
}

func alike(one, other string) bool {
	return one == other ||
		slices.ContainsFunc(OwnMarks(), func(o OwnMark) bool { return o.looksLike(one) && o.looksLike(other) }) ||
		slices.ContainsFunc(freeBeforeSpeakers(), func(group string) bool {
			return strings.Contains(group, one) && strings.Contains(group, other)
		})
}

func marksOf(e Element) []string {
	var names []string
	for _, row := range e.Pattern.Rows {
		for _, piece := range append(slices.Clone(row.Pieces), row.Between) {
			if piece.Mark != "" {
				names = append(names, piece.Mark)
			}
		}
	}
	return names
}

func toldApart(marks []Mark, elements []Element) error {
	theirs := slices.DeleteFunc(slices.Clone(marks), func(m Mark) bool {
		return !slices.ContainsFunc(elements, func(e Element) bool {
			return slices.Contains(speakers(), e.Kind) && slices.Contains(marksOf(e), m.Name)
		})
	})
	for i, one := range theirs {
		for _, other := range theirs[:i] {
			for _, same := range [][2]string{{one.Text, other.Text}, {onWide(one), onWide(other)}} {
				if same[0] == same[1] {
					return fmt.Errorf("marks.%s and marks.%s are both %q, so nobody could tell who says what", other.Name, one.Name, same[0])
				}
				if alike(same[0], same[1]) {
					return fmt.Errorf("marks.%s and marks.%s look alike, %q and %q, so nobody could tell who says what", other.Name, one.Name, same[1], same[0])
				}
			}
		}
	}
	return nil
}

func onWide(m Mark) string {
	if m.ASCII == "" {
		return m.Text
	}
	return m.ASCII
}
