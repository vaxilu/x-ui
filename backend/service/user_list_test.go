package service

import (
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"x-ui/backend/model"
)

// TestUserListStatusFilter 校验按状态筛选的 SQL 与 model.User.Status 一致
func TestUserListStatusFilter(t *testing.T) {
	db := newTestDB(t)
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	users, err := NewUserService(db, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	limited := model.Plan{Name: "基础版", TrafficLimit: 100}
	unlimited := model.Plan{Name: "不限量"}
	if err := db.Create(&[]*model.Plan{&limited, &unlimited}).Error; err != nil {
		t.Fatal(err)
	}
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	rows := []model.User{
		{Username: "disabled", PlanID: limited.ID},
		{Username: "no_plan", Enabled: true},
		{Username: "expired", Enabled: true, PlanID: limited.ID, ExpireAt: &past, TrafficUp: 100},
		{Username: "exhausted", Enabled: true, PlanID: limited.ID, ExpireAt: &future, TrafficUp: 60, TrafficDown: 40},
		{Username: "active", Enabled: true, PlanID: limited.ID, TrafficUp: 99},
		{Username: "active_unlimited", Enabled: true, PlanID: unlimited.ID, TrafficUp: 1 << 40, Remark: "50%_off"},
	}
	for i := range rows {
		rows[i].UUID = rows[i].Username
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	want := map[model.UserStatus][]string{
		model.UserDisabled:  {"disabled"},
		model.UserNoPlan:    {"no_plan"},
		model.UserExpired:   {"expired"},
		model.UserExhausted: {"exhausted"},
		model.UserActive:    {"active_unlimited", "active"},
	}
	for status, names := range want {
		records, total, err := users.List(UserQuery{Page: 1, Size: 20, Status: status})
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, len(records))
		for i, r := range records {
			got[i] = r.Username
			if r.Status != status {
				t.Errorf("筛选 %s 返回的 %s 状态为 %s", status, r.Username, r.Status)
			}
		}
		if total != int64(len(names)) || len(got) != len(names) || len(got) > 0 && got[0] != names[0] {
			t.Errorf("筛选 %s: 期望 %v，得到 %v（total=%d）", status, names, got, total)
		}
	}

	check := func(name string, q UserQuery, wantTotal int64, wantLen int) {
		t.Helper()
		q.Page, q.Size = max(q.Page, 1), max(q.Size, 20)
		records, total, err := users.List(q)
		if err != nil || total != wantTotal || len(records) != wantLen {
			t.Errorf("%s: 期望 total=%d len=%d，得到 total=%d len=%d err=%v", name, wantTotal, wantLen, total, len(records), err)
		}
	}
	none, planID := uint(0), limited.ID
	check("无套餐", UserQuery{PlanID: &none}, 1, 1)
	check("按套餐", UserQuery{PlanID: &planID}, 4, 4)
	check("搜索用户名", UserQuery{Q: "ACTIVE"}, 2, 2)
	check("搜索时 % 和 _ 按字面匹配", UserQuery{Q: "50%_"}, 1, 1)
	check("通配符不匹配其他用户", UserQuery{Q: "%"}, 1, 1)
	check("按角色", UserQuery{Role: model.RoleAdmin}, 0, 0)
	check("搜索与状态组合", UserQuery{Q: "active", Status: model.UserActive, PlanID: &planID}, 1, 1)
	check("第二页", UserQuery{Page: 2, Size: 20}, 6, 0)
}

// TestEnsureAdminUpgradesLegacy 模拟旧库：users 表只有用户名和密码哈希
func TestEnsureAdminUpgradesLegacy(t *testing.T) {
	db := newRawTestDB(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Exec(`CREATE TABLE users (id integer PRIMARY KEY AUTOINCREMENT, username varchar(64) NOT NULL UNIQUE,
		password_hash varchar(255) NOT NULL, created_at datetime, updated_at datetime)`).Error
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO users (username, password_hash) VALUES ('root', ?)`, string(hash)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.Plan{}); err != nil {
		t.Fatal(err)
	}
	users, err := NewUserService(db, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if password, err := users.EnsureAdmin(); err != nil || password != "" {
		t.Fatalf("已有管理员时不应再创建: password=%q err=%v", password, err)
	}
	user, err := users.Login("root", "old-password")
	if err != nil {
		t.Fatalf("旧管理员应能登录: %v", err)
	}
	if user.Role != model.RoleAdmin || !user.Enabled || len(user.UUID) != 36 {
		t.Fatalf("旧管理员应补齐角色和凭据: %+v", user)
	}
}
