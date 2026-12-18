package model

import (
	"testing"
	"time"
)

func TestUserStatus(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Second), now.Add(time.Second)
	limited := &Plan{ID: 1, TrafficLimit: 100}
	unlimited := &Plan{ID: 2}
	cases := []struct {
		name string
		user User
		plan *Plan
		want UserStatus
	}{
		{"禁用优先于其他条件", User{PlanID: 1, ExpireAt: &past, TrafficUp: 100}, limited, UserDisabled},
		{"无套餐", User{Enabled: true}, nil, UserNoPlan},
		{"套餐已不存在", User{Enabled: true, PlanID: 9}, nil, UserNoPlan},
		{"恰好到期", User{Enabled: true, PlanID: 1, ExpireAt: &now}, limited, UserExpired},
		{"到期优先于流量用完", User{Enabled: true, PlanID: 1, ExpireAt: &past, TrafficUp: 100}, limited, UserExpired},
		{"未到期", User{Enabled: true, PlanID: 1, ExpireAt: &future}, limited, UserActive},
		{"恰好用完", User{Enabled: true, PlanID: 1, TrafficUp: 60, TrafficDown: 40}, limited, UserExhausted},
		{"差 1 字节用完", User{Enabled: true, PlanID: 1, TrafficUp: 60, TrafficDown: 39}, limited, UserActive},
		{"套餐不限流量", User{Enabled: true, PlanID: 2, TrafficUp: 1 << 50}, unlimited, UserActive},
	}
	for _, c := range cases {
		if got := c.user.Status(c.plan, now); got != c.want {
			t.Errorf("%s: 期望 %s，得到 %s", c.name, c.want, got)
		}
	}
}
