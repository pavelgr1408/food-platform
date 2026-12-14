package httpx

import (
	"sync"
	"time"
)

type breaker struct {
	mu     sync.Mutex
	cfg    ClientConfig
	now    func() time.Time
	opened func(time.Time)

	generation uint64
	started    time.Time
	calls      int
	failures   int
	openUntil  time.Time
	probing    bool
}

type breakerTicket struct {
	generation uint64
	probe      bool
}

func (b *breaker) allow() (breakerTicket, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.openUntil.IsZero() {
		return breakerTicket{generation: b.generation}, true
	}
	if b.now().Before(b.openUntil) || b.probing {
		return breakerTicket{}, false
	}
	b.probing = true
	return breakerTicket{generation: b.generation, probe: true}, true
}

func (b *breaker) record(ticket breakerTicket, failed, cancelled bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.generation != ticket.generation {
		return
	}
	now := b.now()
	if ticket.probe {
		b.probing = false
		if cancelled {
			return
		}
		if failed {
			b.open(now)
			return
		}
		b.generation++
		b.openUntil, b.started = time.Time{}, now
		b.calls, b.failures = 0, 0
		return
	}
	if cancelled {
		return
	}
	if now.Sub(b.started) >= b.cfg.BreakerWindow {
		b.started, b.calls, b.failures = now, 0, 0
	}
	if !failed && b.cfg.BreakerErrorRate == 1 {
		b.calls, b.failures = 0, 0
		return
	}
	b.calls++
	if failed {
		b.failures++
	}
	if b.calls >= b.cfg.BreakerThreshold && float64(b.failures)/float64(b.calls) >= b.cfg.BreakerErrorRate {
		b.open(now)
	}
}

func (b *breaker) open(now time.Time) {
	b.generation++
	b.openUntil = now.Add(b.cfg.BreakerOpenFor)
	b.opened(now)
}

func (b *breaker) state() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.openUntil.IsZero():
		return "closed"
	case b.now().Before(b.openUntil):
		return "open"
	default:
		return "half_open"
	}
}
