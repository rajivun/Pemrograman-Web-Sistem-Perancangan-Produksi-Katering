package services

import (
	"sync"
	"time"
)

// limiter membatasi percobaan login gagal (anti brute-force). Disimpan di memori proses.
type limiter struct {
	mu            sync.Mutex
	m             map[string]*lentry
	max           int
	window, block time.Duration
}

type lentry struct {
	fails       int
	first       time.Time
	blockedUtil time.Time
}

func newLimiter(max int, window, block time.Duration) *limiter {
	return &limiter{m: map[string]*lentry{}, max: max, window: window, block: block}
}

// check: apakah key sedang diblokir? Jika ya, berapa lama lagi.
func (l *limiter) check(key string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.m[key]; e != nil && now.Before(e.blockedUtil) {
		return true, e.blockedUtil.Sub(now)
	}
	return false, 0
}

func (l *limiter) fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.m) > 10000 { // pembersihan sederhana agar memori tidak membengkak
		for k, e := range l.m {
			if now.After(e.blockedUtil) && now.Sub(e.first) > l.window {
				delete(l.m, k)
			}
		}
	}
	e := l.m[key]
	if e == nil || now.Sub(e.first) > l.window {
		e = &lentry{first: now}
		l.m[key] = e
	}
	e.fails++
	if e.fails >= l.max {
		e.blockedUtil = now.Add(l.block)
		e.fails, e.first = 0, now
	}
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	delete(l.m, key)
	l.mu.Unlock()
}
