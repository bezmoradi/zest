package hide

import "bytes"

const (
	longestSplit = 16 << 10
	escape       = 0x1b
	outside      = 0
)

type stretch struct {
	start int
	end   int
}

type partial struct {
	state      byte
	matched    int
	firstStart int
	lastStart  int
	escapeAt   int
}

type tracker struct {
	secret   []byte
	escapes  Escapes
	at       int
	from     int
	partials []partial
	next     []partial
	places   []int
}

func (k Keys) tracker(secret string) *tracker {
	return &tracker{secret: []byte(secret), escapes: k.Escapes}
}

func (t *tracker) restart() {
	t.at, t.from, t.partials = 0, 0, t.partials[:0]
}

func (t *tracker) forget(count int) {
	t.at -= count
	t.from = max(t.from-count, 0)
	for i := range t.partials {
		p := &t.partials[i]
		p.firstStart -= count
		p.lastStart -= count
		p.escapeAt -= count
	}
}

func (t *tracker) unfinished() int {
	start := t.at
	for _, p := range t.partials {
		start = min(start, p.firstStart)
	}
	return start
}

func (t *tracker) scan(data []byte) []stretch {
	var found []stretch
	for ; t.at < len(data); t.at++ {
		if len(t.partials) == 0 {
			next := bytes.IndexByte(data[t.at:], escape)
			if next < 0 {
				t.at = len(data)
				break
			}
			t.at += next
		}
		start, whole := t.step(data)
		if whole {
			found = append(found, stretch{start, t.at + 1})
			t.from, t.next = t.at+1, t.next[:0]
		}
		t.partials, t.next = t.next, t.partials[:0]
	}
	return found
}

func (t *tracker) step(data []byte) (int, bool) {
	defer t.clearPlaces()
	b := data[t.at]
	if b == escape {
		t.begin(data[t.from:t.at])
	}
	for _, p := range t.partials {
		if t.at-p.firstStart >= longestSplit {
			p.firstStart = p.lastStart
		}
		if t.at-p.lastStart >= longestSplit {
			continue
		}
		if p.state != outside || b == escape {
			t.follow(p, b)
			continue
		}
		if b != t.secret[p.matched] {
			continue
		}
		p.matched++
		if p.matched == len(t.secret) {
			return p.firstStart, true
		}
		t.add(p)
	}
	return 0, false
}

func (t *tracker) begin(before []byte) {
	for n := min(len(t.secret)-1, len(before)); n > 0; n-- {
		n = bytes.LastIndexByte(t.secret[:n], before[len(before)-1]) + 1
		if n > 0 && bytes.HasSuffix(before, t.secret[:n]) {
			t.follow(partial{matched: n, firstStart: t.at - n, lastStart: t.at - n}, escape)
		}
	}
}

func (t *tracker) follow(p partial, b byte) {
	if p.state == outside {
		p.escapeAt = t.at
	}
	next, shown, opened := t.escapes(p.state, b, t.at-p.escapeAt)
	if shown {
		return
	}
	p.state = next
	t.add(p)
	if opened {
		p.state = outside
		t.add(p)
	}
}

func (t *tracker) add(p partial) {
	place := t.place(p)
	for len(t.places) <= place {
		t.places = append(t.places, 0)
	}
	if i := t.places[place]; i > 0 {
		same := &t.next[i-1]
		same.firstStart = min(same.firstStart, p.firstStart)
		same.lastStart = max(same.lastStart, p.lastStart)
		same.escapeAt = max(same.escapeAt, p.escapeAt)
		return
	}
	t.next = append(t.next, p)
	t.places[place] = len(t.next)
}

func (t *tracker) place(p partial) int {
	return int(p.state)*len(t.secret) + p.matched
}

func (t *tracker) clearPlaces() {
	for _, p := range t.next {
		t.places[t.place(p)] = 0
	}
}

func cutOut(data []byte, found []stretch, mark []byte) []byte {
	out := make([]byte, 0, len(data))
	from := 0
	for _, s := range found {
		out = append(append(out, data[from:s.start]...), mark...)
		from = s.end
	}
	return append(out, data[from:]...)
}
