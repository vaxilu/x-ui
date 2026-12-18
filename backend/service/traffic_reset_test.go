package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"x-ui/backend/model"
)

func TestTrafficReset(t *testing.T) {
	db := newTestDB(t)
	now := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	users, err := NewUserService(db, clock)
	if err != nil {
		t.Fatal(err)
	}
	plans, settings, worker := NewPlanService(db, clock), NewSettingService(db, NewWebCertificate(db, clock), clock), NewTrafficResetWorker(db, clock)

	plan := func(name string, reset model.TrafficReset) uint {
		t.Helper()
		p, err := plans.Create(PlanInput{Name: name, TrafficLimit: 10, TrafficReset: reset})
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	never, monthly, userDay := plan("never", ""), plan("monthly", model.ResetMonthStart), plan("user_day", model.ResetUserDay)
	expire := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	input := func(name string, planID uint, expire *time.Time) UserInput {
		return UserInput{Username: name, Role: model.RoleUser, Enabled: true, PlanID: planID, ExpireAt: expire}
	}
	ids := map[string]uint{}
	for _, in := range []UserInput{
		input("none", 0, nil), input("never", never, nil), input("monthly", monthly, nil), input("expire", userDay, &expire), input("created", userDay, nil),
	} {
		u, err := users.Create(in)
		if err != nil {
			t.Fatal(err)
		}
		ids[in.Username] = u.ID
	}
	use := func() {
		t.Helper()
		if err := db.Model(&model.User{}).Where("1 = 1").Updates(map[string]any{"traffic_up": 4, "traffic_down": 6}).Error; err != nil {
			t.Fatal(err)
		}
	}
	run := func() {
		t.Helper()
		if err := worker.runDue(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	// check 检查已用流量和下次清零的时间，next 为空表示不清零
	check := func(step, name string, used int64, next string) {
		t.Helper()
		var u model.User
		if err := db.First(&u, ids[name]).Error; err != nil {
			t.Fatal(err)
		}
		got := ""
		if u.TrafficResetAt != nil {
			got = u.TrafficResetAt.UTC().Format(time.DateTime)
		}
		if u.TrafficUp+u.TrafficDown != used || got != next {
			t.Errorf("%s %s: 已用 %d、下次 %q，期望 %d、%q", step, name, u.TrafficUp+u.TrafficDown, got, used, next)
		}
	}

	use()
	run()
	check("创建", "none", 10, "")
	check("创建", "never", 10, "")
	check("创建", "monthly", 10, "2027-01-01 00:00:00")
	check("创建", "expire", 10, "2026-12-20 00:00:00")
	check("创建", "created", 10, "2027-01-18 00:00:00")

	// 时间已到但后台任务还没处理时修改用户，不能漏掉这次清零
	now = time.Date(2026, 12, 20, 0, 0, 30, 0, time.UTC)
	renewed := time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC)
	if _, err := users.Update(0, ids["expire"], input("expire", userDay, &renewed)); err != nil {
		t.Fatal(err)
	}
	check("到时间未处理", "expire", 10, "2026-12-20 00:00:00")
	run()
	check("清零", "expire", 0, "2026-12-25 00:00:00")
	check("清零", "monthly", 10, "2027-01-01 00:00:00")
	if r, _, err := users.List(UserQuery{Page: 1, Size: 10, Status: model.UserActive}); err != nil || len(r) != 1 || r[0].ID != ids["expire"] {
		t.Errorf("清零后应恢复正常: %v %v", r, err)
	}

	if _, err := users.ResetTraffic(ids["monthly"]); err != nil {
		t.Fatal(err)
	}
	check("手动重置", "monthly", 0, "2027-01-01 00:00:00")

	use()
	if _, err := settings.Update(Settings{Timezone: "Asia/Shanghai"}); err != nil {
		t.Fatal(err)
	}
	check("改时区", "monthly", 10, "2026-12-31 16:00:00")
	check("改时区", "expire", 10, "2026-12-25 00:00:00")
	check("改时区", "never", 10, "")

	// 面板停机错过多个月，只清零一次，直接排到下一次
	now = time.Date(2027, 3, 5, 0, 0, 0, 0, time.UTC)
	run()
	check("错过多次", "monthly", 0, "2027-03-31 16:00:00")
	use()
	run()
	check("重复运行", "monthly", 10, "2027-03-31 16:00:00")

	if _, err := plans.Update(monthly, PlanInput{Name: "monthly", TrafficLimit: 10, TrafficReset: model.ResetUserDay}); err != nil {
		t.Fatal(err)
	}
	check("改重置方式", "monthly", 10, "2027-03-18 00:00:00")
	if _, err := plans.Update(monthly, PlanInput{Name: "monthly", TrafficLimit: 10}); err != nil {
		t.Fatal(err)
	}
	check("改为不重置", "monthly", 10, "")
	if _, err := users.Update(0, ids["none"], input("none", userDay, nil)); err != nil {
		t.Fatal(err)
	}
	check("换套餐", "none", 10, "2027-03-18 00:00:00")
	if _, err := users.Update(0, ids["none"], input("none", 0, nil)); err != nil {
		t.Fatal(err)
	}
	check("取消套餐", "none", 10, "")
	if _, err := plans.Create(PlanInput{Name: "x", TrafficReset: "weekly"}); !errors.Is(err, ErrPlanInvalid) {
		t.Errorf("未知的重置方式: %v", err)
	}
}

func TestSettings(t *testing.T) {
	db := newTestDB(t)
	s := NewSettingService(db, NewWebCertificate(db, time.Now), time.Now)
	want := func(timezone string) {
		t.Helper()
		if got, err := s.Get(); err != nil || got.Timezone != timezone {
			t.Errorf("得到 %+v %v，期望 %s", got, err, timezone)
		}
	}
	want("UTC")
	for _, timezone := range []string{"Asia/Shanghai", "UTC", "America/New_York"} {
		if _, err := s.Update(Settings{Timezone: timezone}); err != nil {
			t.Fatal(err)
		}
		want(timezone)
	}
	for _, timezone := range []string{"", "Local", "Nope/Nope", "../etc/passwd"} {
		if _, err := s.Update(Settings{Timezone: timezone}); !errors.Is(err, ErrSettingInvalid) {
			t.Errorf("%q 应被拒绝: %v", timezone, err)
		}
	}
	want("America/New_York")
}
