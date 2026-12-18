package model

import (
	"testing"
	"time"
)

func TestTrafficResetNext(t *testing.T) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		name              string
		reset             TrafficReset
		anchor, now, want string
		loc               *time.Location
	}{
		{"每月 1 日", ResetMonthStart, "2026-01-15T08:00:00Z", "2026-12-18T00:00:00Z", "2027-01-01T00:00:00Z", time.UTC},
		{"恰好在清零时刻", ResetMonthStart, "2026-01-15T08:00:00Z", "2027-01-01T00:00:00Z", "2027-02-01T00:00:00Z", time.UTC},
		{"1 日按时区", ResetMonthStart, "2026-01-15T08:00:00Z", "2026-12-31T16:00:00Z", "2027-01-31T16:00:00Z", shanghai},
		{"本月还没到", ResetUserDay, "2027-06-20T08:30:05Z", "2026-12-18T00:00:00Z", "2026-12-20T08:30:05Z", time.UTC},
		{"本月已过", ResetUserDay, "2027-06-10T00:00:00Z", "2026-12-18T00:00:00Z", "2027-01-10T00:00:00Z", time.UTC},
		{"31 日遇到 2 月", ResetUserDay, "2027-12-31T00:00:00Z", "2027-01-31T00:00:00Z", "2027-02-28T00:00:00Z", time.UTC},
		{"31 日遇到闰年 2 月", ResetUserDay, "2027-12-31T00:00:00Z", "2028-01-31T00:00:00Z", "2028-02-29T00:00:00Z", time.UTC},
		{"小月之后恢复 31 日", ResetUserDay, "2027-12-31T00:00:00Z", "2027-04-30T00:00:00Z", "2027-05-31T00:00:00Z", time.UTC},
		// 上海 3 月 1 日 0 点在 UTC 是 2 月 28 日，日期要按上海算
		{"到期日按时区", ResetUserDay, "2027-02-28T16:00:00Z", "2027-01-10T00:00:00Z", "2027-01-31T16:00:00Z", shanghai},
	} {
		got := c.reset.next(at(c.anchor), at(c.now), c.loc)
		if got == nil || !got.Equal(at(c.want)) {
			t.Errorf("%s: 得到 %v，期望 %s", c.name, got, c.want)
		}
	}
	if got := ResetNever.next(at("2027-01-01T00:00:00Z"), at("2026-12-18T00:00:00Z"), time.UTC); got != nil {
		t.Errorf("不重置时应为 nil，得到 %v", got)
	}
}
