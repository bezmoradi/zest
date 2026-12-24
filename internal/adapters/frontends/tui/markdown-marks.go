package tui

import "strings"

const unclosed = -1

var emphasisMarkers = [...]string{"*", "**", "_", "__"}

type inlineMarks struct {
	text   string
	places []markPlace
	links  map[int]int
}

type markPlace struct {
	codeEnd    int
	insideCode int
	bracket    int
	addressEnd int
	angle      int
	closers    [len(emphasisMarkers)]int
}

func readMarks(text string) inlineMarks {
	end := len(text)
	m := inlineMarks{text: text, places: make([]markPlace, end+2), links: map[int]int{}}
	after := markPlace{codeEnd: unclosed, insideCode: unclosed, bracket: unclosed, addressEnd: end, angle: unclosed}
	for i := range after.closers {
		after.closers[i] = unclosed
	}
	m.places[end], m.places[end+1] = after, after
	backticks := map[int]int{}
	run := 0
	for i := end - 1; i >= 0; i-- {
		if i+1 < end && text[i+1] == text[i] {
			run++
		} else {
			run = 1
		}
		m.places[i] = m.place(i, run, backticks)
		if text[i] == '`' && (i == 0 || text[i-1] != '`') {
			backticks[run] = i
		}
	}
	m.markInsideCode()
	return m
}

func (m inlineMarks) markInsideCode() {
	var open []int
	for at := range len(m.text) {
		for len(open) > 0 && m.places[open[len(open)-1]].codeEnd <= at {
			open = open[:len(open)-1]
		}
		m.places[at].insideCode = unclosed
		if len(open) > 0 {
			m.places[at].insideCode = open[len(open)-1]
		}
		if m.places[at].codeEnd != unclosed {
			open = append(open, at)
		}
	}
}

func (m inlineMarks) place(at, run int, backticks map[int]int) markPlace {
	next := m.places[at+1]
	p := markPlace{codeEnd: unclosed, bracket: next.bracket, addressEnd: next.addressEnd, angle: next.angle, closers: next.closers}
	switch c := m.text[at]; c {
	case '\\':
		p.bracket, p.closers = m.places[at+2].bracket, m.places[at+2].closers
	case '`':
		p.bracket, p.closers = m.places[at+run].bracket, m.places[at+run].closers
		if closing, ok := backticks[run]; ok {
			p.codeEnd = closing + run
			p.bracket, p.closers = m.places[p.codeEnd].bracket, m.places[p.codeEnd].closers
		}
	case '[':
		if next.bracket != unclosed {
			p.bracket = m.places[next.bracket+1].bracket
		}
	case ']':
		p.bracket = at
	case '(':
		if next.addressEnd < len(m.text) && m.text[next.addressEnd] == ')' {
			p.addressEnd = m.places[next.addressEnd+1].addressEnd
		}
	case ')', ' ':
		p.addressEnd = at
	case '\n':
		p.addressEnd, p.angle = at, at
	case '>':
		p.angle = at
	case '*', '_':
		p.closers = m.places[at+run].closers
		for i, marker := range emphasisMarkers {
			if marker[0] == c && closesEmphasis(m.text, at, run, len(marker)) {
				p.closers[i] = at + run - len(marker)
			}
		}
	}
	return p
}

func (m inlineMarks) codeSpan(at int) (string, int, bool) {
	end := m.places[at].codeEnd
	if end == unclosed {
		return "", 0, false
	}
	run := runLength(m.text[at:], '`')
	content := strings.ReplaceAll(m.text[at+run:end-run], "\n", " ")
	if len(content) >= 2 && content[0] == ' ' && content[len(content)-1] == ' ' && strings.TrimSpace(content) != "" {
		content = content[1 : len(content)-1]
	}
	return content, end, true
}

func (m inlineMarks) codeCrosses(from, to int) bool {
	return m.places[to].insideCode >= from
}

type inlineLink struct {
	labelFrom, labelTo int
	url                string
	end                int
}

func (m inlineMarks) link(at, to int) (inlineLink, bool) {
	if at >= to || m.text[at] != '[' {
		return inlineLink{}, false
	}
	bracket := m.places[at+1].bracket
	if bracket == unclosed || bracket+1 >= to || m.text[bracket+1] != '(' {
		return inlineLink{}, false
	}
	from := skipAny(m.text, bracket+2, " ")
	addressEnd := m.places[from].addressEnd
	url, after := m.text[from:addressEnd], addressEnd
	if from < to && m.text[from] == '<' {
		angle := m.places[from].angle
		if angle == unclosed || m.text[angle] != '>' {
			return inlineLink{}, false
		}
		url, after = m.text[from+1:angle], angle+1
	}
	end := m.linkEnd(after)
	if end == unclosed || end > to {
		return inlineLink{}, false
	}
	return inlineLink{labelFrom: at + 1, labelTo: bracket, url: url, end: end}, true
}

func (m inlineMarks) linkEnd(addressEnd int) int {
	end, known := m.links[addressEnd]
	if !known {
		end = readLinkEnd(m.text, addressEnd)
		m.links[addressEnd] = end
	}
	return end
}

func readLinkEnd(text string, at int) int {
	at = skipAny(text, at, " \n")
	if at < len(text) && (text[at] == '"' || text[at] == '\'') {
		title := strings.IndexByte(text[at+1:], text[at])
		if title < 0 {
			return unclosed
		}
		at = skipAny(text, at+title+2, " \n")
	}
	if at >= len(text) || text[at] != ')' {
		return unclosed
	}
	return at + 1
}

func skipAny(text string, at int, skipped string) int {
	return len(text) - len(strings.TrimLeft(text[at:], skipped))
}

func (m inlineMarks) emphasis(at, to int) (string, int, bool, bool) {
	run := runLength(m.text[at:to], m.text[at])
	if !opensEmphasis(m.text[:to], at, run) {
		return "", 0, false, false
	}
	for i := len(emphasisMarkers) - 1; i >= 0; i-- {
		marker := emphasisMarkers[i]
		if !strings.HasPrefix(m.text[at:at+run], marker) {
			continue
		}
		if closer := m.places[at+run].closers[i]; closer != unclosed && closer+len(marker) <= to {
			return m.text[at+len(marker) : closer], closer + len(marker), len(marker) == 2, true
		}
	}
	return "", 0, false, false
}

func opensEmphasis(text string, at, run int) bool {
	next := at + run
	if next >= len(text) || isSpace(text[next]) {
		return false
	}
	return text[at] != '_' || at == 0 || !isWordByte(text[at-1])
}

func closesEmphasis(text string, at, run, size int) bool {
	if at == 0 || isSpace(text[at-1]) || run != size && (size != 2 || run < 2) {
		return false
	}
	end := at + run
	return text[at] != '_' || end >= len(text) || !isWordByte(text[end])
}
