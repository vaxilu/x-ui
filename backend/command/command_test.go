package command

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"x-ui/backend/config"
	"x-ui/backend/model"
	"x-ui/backend/service"
)

func run(args ...string) (code int, out, errOut string) {
	var o, e bytes.Buffer
	code = (&Runner{Out: &o, Err: &e}).Run(args)
	return code, o.String(), e.String()
}

// newPanel 建立启动过一次的面板目录，users 为空时没有任何用户
func newPanel(t *testing.T, users ...model.User) (string, *gorm.DB) {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := cfg.DB.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.Close()
		}
	})
	if err := db.AutoMigrate(&model.User{}, &model.Plan{}, &model.PlanGroup{}, &model.Setting{}, &model.Certificate{}); err != nil {
		t.Fatal(err)
	}
	for i := range users {
		users[i].UUID, users[i].SubToken = users[i].Username, users[i].Username
		if err := db.Create(&users[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	return dir, db
}

func TestResetPassword(t *testing.T) {
	admin := model.User{Username: "root", Role: model.RoleAdmin, PasswordHash: "old", Enabled: true}
	second := model.User{Username: "bob", Role: model.RoleAdmin, PasswordHash: "old", Enabled: true}
	plain := model.User{Username: "tom", Role: model.RoleUser, Enabled: true}

	for name, c := range map[string]struct {
		users []model.User
		args  []string
		reset string
		err   string
	}{
		"一个管理员":     {users: []model.User{plain, admin}, reset: "root"},
		"多个管理员":     {users: []model.User{admin, second}, err: "root、bob"},
		"多个管理员并指定":  {users: []model.User{admin, second}, args: []string{"-username", "bob"}, reset: "bob"},
		"指定普通用户":    {users: []model.User{admin, plain}, args: []string{"-username", "tom"}, err: service.ErrUserNotAdmin.Error()},
		"指定不存在的用户":  {users: []model.User{admin}, args: []string{"-username", "nobody"}, err: service.ErrUserNotFound.Error()},
		"还没有任何用户":   {err: service.ErrNoAdmin.Error()},
		"多个管理员时不猜测": {users: []model.User{second, admin}, args: []string{"-username", ""}, err: "bob、root"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, db := newPanel(t, append([]model.User(nil), c.users...)...)
			code, out, errOut := run(append([]string{"reset-password", "-dir", dir}, c.args...)...)
			if c.err != "" {
				if code != 1 || out != "" || !strings.Contains(errOut, c.err) {
					t.Fatalf("%d %q %q", code, out, errOut)
				}
			} else if code != 0 || errOut != "" || !strings.Contains(out, c.reset) {
				t.Fatalf("%d %q %q", code, out, errOut)
			}
			users, err := service.NewUserService(db, time.Now)
			if err != nil {
				t.Fatal(err)
			}
			if c.reset != "" {
				_, rest, _ := strings.Cut(out, "新密码: ")
				password, _, _ := strings.Cut(rest, "（")
				if _, err := users.Login(c.reset, password); err != nil {
					t.Fatalf("新密码不能登录: %v", err)
				}
			}
			var rows []model.User
			if err := db.Find(&rows).Error; err != nil {
				t.Fatal(err)
			}
			for _, u := range rows {
				if u.Username != c.reset && u.PasswordHash != "old" && u.Role == model.RoleAdmin {
					t.Errorf("%s 的密码不应改变", u.Username)
				}
			}
		})
	}
}

func TestRejects(t *testing.T) {
	list := func(dir string) string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err.Error()
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return strings.Join(names, ",")
	}
	empty := t.TempDir()
	noDB := t.TempDir()
	if _, err := config.Load(noDB); err != nil {
		t.Fatal(err)
	}
	// 只有旧版的表
	old, db := newPanel(t)
	if err := db.Migrator().DropTable(&model.Setting{}); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(empty, "missing")
	for _, command := range []string{"reset-password", "disable-https"} {
		for _, dir := range []string{empty, missing, noDB, old} {
			before := list(dir)
			if code, out, errOut := run(command, "-dir", dir); code != 1 || out != "" || errOut == "" {
				t.Errorf("%s %s: %d %q %q", command, dir, code, out, errOut)
			}
			if after := list(dir); after != before {
				t.Errorf("%s %s: 文件 %s → %s", command, dir, before, after)
			}
		}
	}
	for _, args := range [][]string{{"nope"}, {"disable-https", "extra"}, {"disable-https", "-nope"}, {"disable-https", "-username", "x"}} {
		if code, _, errOut := run(args...); code != 2 || !strings.Contains(errOut, "用法") {
			t.Errorf("%v: %d %q", args, code, errOut)
		}
	}
}

func TestDisableHTTPS(t *testing.T) {
	dir, db := newPanel(t)
	if err := db.Create(&model.Setting{Key: "web_certificate_id", Value: "3"}).Error; err != nil {
		t.Fatal(err)
	}
	// 没有启用时再执行一次也成功
	for range 2 {
		if code, out, errOut := run("disable-https", "-dir", dir); code != 0 || out == "" || errOut != "" {
			t.Fatalf("%d %q %q", code, out, errOut)
		}
	}
	settings := service.NewSettingService(db, service.NewWebCertificate(db, time.Now), time.Now)
	if got, err := settings.Get(); err != nil || got.CertificateID != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}
