package assistant

import (
	"sync"
	"time"
)

// Usage limits (CA-8, D9), in memory: the machine runs one inference at a
// time, so no person nor household may take it over.
const (
	PersonMax    = 10
	PersonWindow = 10 * time.Minute
	HouseMax     = 60
	HouseWindow  = time.Hour
)

// gate lets one inference run at a time in the whole process, without a
// queue: whoever arrives while it is busy is told so (503).
type gate struct{ ch chan struct{} }

func newGate() *gate { return &gate{ch: make(chan struct{}, 1)} }

func (g *gate) tryAcquire() bool {
	select {
	case g.ch <- struct{}{}:
		return true
	default:
		return false
	}
}

func (g *gate) release() { <-g.ch }

func (g *gate) busy() bool { return len(g.ch) > 0 }

// limiter counts proposals per person and per household in sliding windows.
type limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newLimiter() *limiter { return &limiter{hits: map[string][]time.Time{}} }

// Limit outcomes.
const (
	limitOK = iota
	limitPerson
	limitHouse
)

// take counts one proposal of person in house at now, unless a limit is
// already reached (then nothing is counted).
func (l *limiter) take(person, house string, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	pk, hk := "p/"+person, "h/"+house
	for k, v := range l.hits {
		window := HouseWindow
		if k[0] == 'p' {
			window = PersonWindow
		}
		kept := v[:0]
		for _, t := range v {
			if now.Sub(t) < window {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(l.hits, k)
		} else {
			l.hits[k] = kept
		}
	}
	switch {
	case len(l.hits[pk]) >= PersonMax:
		return limitPerson
	case len(l.hits[hk]) >= HouseMax:
		return limitHouse
	}
	l.hits[pk] = append(l.hits[pk], now)
	l.hits[hk] = append(l.hits[hk], now)
	return limitOK
}
