package hide

import "bytes"

const (
	longestSplit  = 16 << 10
	longestString = 4096
	escape        = 0x1b
	bell          = 0x07
	cancel        = 0x18
	substitute    = 0x1a
	deleted       = 0x7f
	nowhere       = -1
)

type stretch struct {
	start int
	end   int
}

func replaceSplit(data []byte, secrets [][]byte, mark []byte) ([]byte, int) {
	if bytes.IndexByte(data, escape) < 0 {
		return data, len(data)
	}
	unfinished := len(data)
	for i := 0; i < len(secrets); i++ {
		found, open := splits(data, secrets[i])
		if len(found) > 0 {
			data = cutOut(data, found, mark)
			unfinished, i = len(data), -1
			continue
		}
		unfinished = min(unfinished, open)
	}
	return data, unfinished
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

func splits(data, secret []byte) ([]stretch, int) {
	var found []stretch
	unfinished, done := len(data), 0
	for at := bytes.IndexByte(data, escape); at >= 0; at = nextEscape(data, at) {
		for n := min(len(secret)-1, at-done); n > 0; n-- {
			n = bytes.LastIndexByte(secret[:n], data[at-1]) + 1
			if n == 0 {
				break
			}
			if !bytes.HasSuffix(data[:at], secret[:n]) {
				continue
			}
			start := at - n
			end, open := follow(data[:min(len(data), start+longestSplit)], at, secret[n:])
			if end != nowhere {
				found = append(found, stretch{start, end})
				done = end
				break
			}
			if open && len(data)-start < longestSplit {
				unfinished = min(unfinished, start)
			}
		}
	}
	return found, unfinished
}

func nextEscape(data []byte, at int) int {
	next := bytes.IndexByte(data[at+1:], escape)
	if next < 0 {
		return nowhere
	}
	return at + 1 + next
}

func follow(data []byte, at int, rest []byte) (int, bool) {
	for len(rest) > 0 {
		switch {
		case at >= len(data):
			return nowhere, true
		case data[at] == rest[0]:
			at, rest = at+1, rest[1:]
			continue
		case data[at] != escape:
			return nowhere, false
		}
		after, aborted, open := skipEscape(data, at)
		if aborted != nowhere {
			end, goesOn := follow(data, aborted, rest)
			if end != nowhere {
				return end, false
			}
			open = open || goesOn
		}
		if after == nowhere {
			return nowhere, open
		}
		if aborted != nowhere {
			end, goesOn := follow(data, after, rest)
			return end, end == nowhere && (open || goesOn)
		}
		at = after
	}
	return at, false
}

func skipEscape(data []byte, at int) (after, aborted int, open bool) {
	kind := at + 1
	for kind < len(data) && data[kind] == deleted {
		kind++
	}
	if kind == len(data) {
		return nowhere, nowhere, true
	}
	switch b := data[kind]; {
	case b == escape:
		return kind, nowhere, false
	case b == '[':
		after, open = skipUntilFinal(data, kind+1, '@')
		return after, nowhere, open
	case bytes.IndexByte([]byte("]PX^_"), b) >= 0:
		after, open = skipString(data, kind+1, at+longestString, b)
		return after, kind + 1, open
	case b >= ' ' && b < '0':
		after, open = skipUntilFinal(data, kind+1, '0')
		return after, nowhere, open
	case b >= '0' && b < deleted:
		return kind + 1, nowhere, false
	}
	return nowhere, nowhere, false
}

func skipUntilFinal(data []byte, at int, final byte) (int, bool) {
	for ; at < len(data); at++ {
		switch b := data[at]; {
		case b == escape:
			return at, false
		case b >= final && b < deleted:
			return at + 1, false
		case b < ' ' || b > deleted:
			return nowhere, false
		}
	}
	return nowhere, true
}

func skipString(data []byte, at, limit int, kind byte) (int, bool) {
	for ; at < limit; at++ {
		if at == len(data) {
			return nowhere, true
		}
		switch b := data[at]; {
		case b == escape:
			return at, false
		case b == cancel, b == substitute, b == bell && kind == ']':
			return at + 1, false
		case b == '\n' && kind != 'P':
			return nowhere, false
		}
	}
	return nowhere, false
}
