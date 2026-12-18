package service

import (
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestLimiter() (*LoginLimiter, *fakeClock) {
	clock := &fakeClock{t: time.Unix(1_000_000, 0)}
	l := NewLoginLimiter(3, 10*time.Minute, 5*time.Minute)
	l.now = clock.now
	return l, clock
}

func TestLoginLimiterLocksAtMax(t *testing.T) {
	l, clock := newTestLimiter()
	l.Fail("ip")
	l.Fail("ip")
	if !l.Allowed("ip") {
		t.Fatal("未达到上限前不应锁定")
	}
	l.Fail("ip")
	if l.Allowed("ip") {
		t.Fatal("达到上限后应锁定")
	}
	if !l.Allowed("other") {
		t.Fatal("锁定不应影响其他 IP")
	}
	clock.advance(5*time.Minute - time.Second)
	if l.Allowed("ip") {
		t.Fatal("锁定期内应保持锁定")
	}
	clock.advance(time.Second)
	if !l.Allowed("ip") {
		t.Fatal("锁定期结束后应放行")
	}
	l.Fail("ip")
	if !l.Allowed("ip") {
		t.Fatal("解锁后应重新计数，而不是立即再次锁定")
	}
}

func TestLoginLimiterWindowExpires(t *testing.T) {
	l, clock := newTestLimiter()
	l.Fail("ip")
	l.Fail("ip")
	clock.advance(10 * time.Minute)
	l.Fail("ip")
	if !l.Allowed("ip") {
		t.Fatal("窗口过期后旧的失败次数不应累计")
	}
}

func TestLoginLimiterReset(t *testing.T) {
	l, _ := newTestLimiter()
	l.Fail("ip")
	l.Fail("ip")
	l.Reset("ip")
	l.Fail("ip")
	l.Fail("ip")
	if !l.Allowed("ip") {
		t.Fatal("登录成功后应清零计数")
	}
}
