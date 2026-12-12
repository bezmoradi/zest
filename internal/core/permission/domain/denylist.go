package domain

type Denylist struct {
	Entries []Entry
}

func (d Denylist) Match(calls [][]string) (Entry, bool) {
	for _, words := range calls {
		for _, e := range d.Entries {
			if e.Matches(words) {
				return e, true
			}
		}
	}
	return Entry{}, false
}
