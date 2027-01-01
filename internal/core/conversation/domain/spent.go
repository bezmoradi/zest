package domain

import "math"

type Spent struct {
	MicroUSD int64
	Untold   int64
}

func (u Usage) Spent() Spent {
	s := Spent{MicroUSD: max(u.CostMicroUSD, 0)}
	if u.CostUnknown {
		s.Untold = 1
	}
	return s
}

func (s Spent) Add(o Spent) Spent {
	if s.MicroUSD > math.MaxInt64-o.MicroUSD {
		o.MicroUSD = math.MaxInt64 - s.MicroUSD
	}
	return Spent{MicroUSD: s.MicroUSD + o.MicroUSD, Untold: s.Untold + o.Untold}
}

func (s Spent) Since(before Spent) Spent {
	return Spent{MicroUSD: s.MicroUSD - before.MicroUSD, Untold: s.Untold - before.Untold}
}

func (s Spent) AtLeast() bool {
	return s.Untold > 0
}

func (s Spent) Text(dollars func(microUSD int64) string) string {
	switch {
	case !s.AtLeast():
		return dollars(s.MicroUSD)
	case s.MicroUSD == 0:
		return ""
	}
	return "at least " + dollars(s.MicroUSD)
}
