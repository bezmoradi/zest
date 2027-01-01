package domain

import (
	stdsync "sync"
	"time"
)

const unseenAsks = "Zest couldn't look at every place the command reaches"

type looks struct {
	left   time.Duration
	over   bool
	missed string
}

type openLook struct {
	ended   <-chan struct{}
	hadTime bool
}

type openLooks struct {
	mu   stdsync.Mutex
	open map[string]openLook
}

var unanswered = openLooks{open: map[string]openLook{}}

func Look[T any](e *Effort, place string, look func() T) (found T, seen bool) {
	if e == nil {
		return look(), true
	}
	if !e.MayLook(place) || !e.answers(place) {
		e.endLooks(place)
		return found, false
	}
	ended, took, before := make(chan struct{}), time.Duration(0), e.looks.left
	var answer T
	go func() {
		defer close(ended)
		started := time.Now()
		answer = look()
		took = time.Since(started)
	}()
	if e.waitsFor(ended) {
		e.looks.left = max(before-took, e.looks.left-lookingSlice)
		return answer, true
	}
	unanswered.put(place, openLook{ended: ended, hadTime: e.looks.left <= 0})
	e.endLooks(place)
	return found, false
}

func (e *Effort) waitsFor(ended <-chan struct{}) bool {
	for e.looks.left > 0 {
		slice := min(e.looks.left, lookingSlice)
		limit := time.NewTimer(slice)
		select {
		case <-ended:
			limit.Stop()
			return true
		case <-limit.C:
			e.looks.left -= slice
		case <-e.stopped:
			limit.Stop()
			return false
		}
	}
	return isClosed(ended)
}

func (e *Effort) answers(place string) bool {
	open, found := unanswered.at(place)
	if !found {
		return true
	}
	if !isClosed(open.ended) && (open.hadTime || !e.waitsFor(open.ended)) {
		unanswered.put(place, openLook{ended: open.ended, hadTime: open.hadTime || e.looks.left <= 0})
		return false
	}
	unanswered.forget(place)
	return true
}

func isClosed(ended <-chan struct{}) bool {
	select {
	case <-ended:
		return true
	default:
		return false
	}
}

func (o *openLooks) at(place string) (openLook, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	open, found := o.open[place]
	return open, found
}

func (o *openLooks) put(place string, open openLook) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.open[place] = open
}

func (o *openLooks) forget(place string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.open, place)
}

func (e *Effort) endLooks(place string) {
	e.looks.over = true
	e.Missed(place)
}

func (e *Effort) Missed(place string) {
	if e != nil && e.looks.missed == "" {
		e.looks.missed = place
	}
}

func (e *Effort) MissedAny() bool {
	return e != nil && e.looks.missed != ""
}

func (s Spot) HoldIfUnseen(hold Hold, tooLong bool) Hold {
	if !s.Effort.MissedAny() || len(s.Kinds) == 0 || hold.Asks() && (tooLong || !hold.TooLong()) {
		return hold
	}
	return Hold{kindless: unseenAsks, subject: shortSubject(Tilde(s.Effort.looks.missed, s.Places.Home))}
}

func (e *Effort) UnseenAsks(home string) string {
	return about(unseenAsks, Tilde(e.looks.missed, home))
}

func (p Places) looking(effort *Effort, holdsNothing func(path string) bool) Places {
	if isRepository := looked(effort, p.IsRepository); isRepository != nil {
		p.IsRepository = func(path string) bool {
			return (holdsNothing == nil || !holdsNothing(path)) && isRepository(path)
		}
	}
	p.OwnsFolder = looked(effort, p.OwnsFolder)
	p.TooLong = looked(effort, p.TooLong)
	if respelled := p.Respelled; respelled != nil {
		p.Respelled = func(path string, folders []string) (string, bool) {
			answer, _ := Look(effort, path, func() string {
				below, _ := respelled(path, folders)
				return below
			})
			return answer, answer != ""
		}
	}
	return p
}

func looked(effort *Effort, is func(path string) bool) func(path string) bool {
	if is == nil {
		return nil
	}
	return func(path string) bool {
		answer, _ := Look(effort, path, func() bool { return is(path) })
		return answer
	}
}
