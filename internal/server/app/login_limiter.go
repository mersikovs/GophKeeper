package app

import (
	"sync"
	"time"
)

const (
	loginAttemptLimit  = 10
	loginAttemptWindow = 15 * time.Minute

	ipAttemptLimit = 60

	loginFailureLimit  = 10
	ipFailureLimit     = 50
	loginFailureWindow = 15 * time.Minute
	loginLockout       = 15 * time.Minute

	maxPendingPerLogin = 3
	maxPendingPerIP    = 20
)

type attemptCounter struct {
	start time.Time
	count int
}

type failureCounter struct {
	start        time.Time
	count        int
	blockedUntil time.Time
}

type loginLimiter struct {
	mu          sync.Mutex
	attempts    map[string]attemptCounter
	failures    map[string]failureCounter
	lastCleanup time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{
		attempts: make(map[string]attemptCounter),
		failures: make(map[string]failureCounter),
	}
}

func loginKey(login string) string { return "login:" + login }

func ipKey(ip string) string { return "ip:" + ip }

func (l *loginLimiter) allow(login, ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleanup(now)

	if l.blockedLocked(loginKey(login), now) {
		return false
	}
	if ip != "" && l.blockedLocked(ipKey(ip), now) {
		return false
	}
	if !consumeAttempt(l.attempts, loginKey(login), loginAttemptLimit, loginAttemptWindow, now) {
		return false
	}
	if ip != "" && !consumeAttempt(l.attempts, ipKey(ip), ipAttemptLimit, loginAttemptWindow, now) {
		return false
	}
	return true
}

func (l *loginLimiter) allowFinish(ip string, now time.Time) bool {
	if ip == "" {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleanup(now)
	return !l.blockedLocked(ipKey(ip), now)
}

func (l *loginLimiter) fail(login, ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleanup(now)

	if login != "" {
		bumpFailure(l.failures, loginKey(login), loginFailureLimit, loginFailureWindow, loginLockout, now)
	}
	if ip != "" {
		bumpFailure(l.failures, ipKey(ip), ipFailureLimit, loginFailureWindow, loginLockout, now)
	}
}

func (l *loginLimiter) succeed(login string) {
	if login == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, loginKey(login))
}

func (l *loginLimiter) blockedLocked(key string, now time.Time) bool {
	f, ok := l.failures[key]
	return ok && f.blockedUntil.After(now)
}

func consumeAttempt(attempts map[string]attemptCounter, key string, limit int, window time.Duration, now time.Time) bool {
	c, ok := attempts[key]
	if !ok || now.Sub(c.start) >= window {
		c = attemptCounter{start: now}
	}
	if c.count >= limit {
		attempts[key] = c
		return false
	}
	c.count++
	attempts[key] = c
	return true
}

func bumpFailure(failures map[string]failureCounter, key string, limit int, window, lockout time.Duration, now time.Time) {
	f, ok := failures[key]
	if !ok || now.Sub(f.start) >= window {
		f = failureCounter{start: now}
	}
	f.count++
	if f.count >= limit {
		f.blockedUntil = now.Add(lockout)
	}
	failures[key] = f
}

func (l *loginLimiter) cleanup(now time.Time) {
	if now.Sub(l.lastCleanup) < time.Minute {
		return
	}
	l.lastCleanup = now
	for key, c := range l.attempts {
		if now.Sub(c.start) >= loginAttemptWindow {
			delete(l.attempts, key)
		}
	}
	for key, f := range l.failures {
		if now.Sub(f.start) >= loginFailureWindow && !f.blockedUntil.After(now) {
			delete(l.failures, key)
		}
	}
}
