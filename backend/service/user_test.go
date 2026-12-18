package service

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"x-ui/backend/model"
)

// newRawTestDB 打开一个空库，不建表
func newRawTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := newRawTestDB(t)
	if err := db.AutoMigrate(&model.User{}, &model.Plan{}, &model.PlanGroup{}, &model.Setting{}, &model.Node{}, &model.NodeGroupMember{}, &model.CoreBatch{}, &model.Inbound{}, &model.DNSAccount{}, &model.Certificate{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestUserServiceLogin(t *testing.T) {
	users, err := NewUserService(newTestDB(t), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	password, err := users.EnsureAdmin()
	if err != nil || password == "" {
		t.Fatalf("首次应创建 admin: password=%q err=%v", password, err)
	}
	if again, err := users.EnsureAdmin(); err != nil || again != "" {
		t.Fatalf("已有用户时不应再创建: password=%q err=%v", again, err)
	}

	if _, err := users.Login("nobody", password); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("用户不存在: 期望 ErrInvalidCredentials，得到 %v", err)
	}
	if _, err := users.Login("admin", password+"x"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("密码错误: 期望 ErrInvalidCredentials，得到 %v", err)
	}
	user, err := users.Login("admin", password)
	if err != nil || user.Username != "admin" {
		t.Fatalf("正确密码应登录成功: user=%v err=%v", user, err)
	}
}

func TestJWTSecretStable(t *testing.T) {
	db := newTestDB(t)
	settings := NewSettingService(db, NewWebCertificate(db, time.Now), time.Now)
	first, err := settings.JWTSecret()
	if err != nil || len(first) != 32 {
		t.Fatalf("len=%d err=%v", len(first), err)
	}
	second, err := settings.JWTSecret()
	if err != nil || string(first) != string(second) {
		t.Fatal("再次读取应返回同一个密钥")
	}
}
