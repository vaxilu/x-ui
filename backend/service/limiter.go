package service

import (
	"sync"
	"time"
)

// LoginLimiter 按 key（客户端 IP）统计登录失败次数：window 内失败 max 次后锁定 lock 时长。
// 计数只在内存中，进程重启后清零。
type LoginLimiter struct {
	max    int
	window time.Duration
	lock   time.Duration
	now    func() time.Time

	mu      sync.Mutex
	entries map[string]*limiterEntry
}

type limiterEntry struct {
	failures    int
	windowStart time.Time
	lockedUntil time.Time
}

func NewLoginLimiter(max int, window, lock time.Duration) *LoginLimiter {
	return &LoginLimiter{
		max:     max,
		window:  window,
		lock:    lock,
		now:     time.Now,
		entries: make(map[string]*limiterEntry),
	}
}

func (l *LoginLimiter) Allowed(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[key]
	return e == nil || !l.now().Before(e.lockedUntil)
}

func (l *LoginLimiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e := l.entries[key]
	if e == nil || now.Sub(e.windowStart) >= l.window {
		if len(l.entries) >= 1024 {
			l.prune(now)
		}
		e = &limiterEntry{windowStart: now}
		l.entries[key] = e
	}
	e.failures++
	if e.failures >= l.max {
		e.lockedUntil = now.Add(l.lock)
		// 锁定期结束后的下一次失败重新开窗计数
		e.failures = 0
		e.windowStart = time.Time{}
	}
}

func (l *LoginLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// prune 清掉窗口和锁定都已过期的记录，防止大量不同 IP 让 map 无限增长
func (l *LoginLimiter) prune(now time.Time) {
	for k, e := range l.entries {
		if now.Sub(e.windowStart) >= l.window && !now.Before(e.lockedUntil) {
			delete(l.entries, k)
		}
	}
}
