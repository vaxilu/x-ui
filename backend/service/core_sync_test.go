package service

import (
	"fmt"
	"net/netip"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"x-ui/backend/config"
	"x-ui/backend/model"
	"x-ui/proxy"
)

func TestOnlineElsewhere(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := NewCoreStatusStore()
	s.now = func() time.Time { return now }
	report := func(node uint, ips ...string) {
		o := proxy.UserOnline{UserID: 1}
		for _, ip := range ips {
			o.IPs = append(o.IPs, netip.MustParseAddr(ip))
		}
		s.Report(node, proxy.Xray, CoreStatus{Online: []proxy.UserOnline{o, {UserID: 2, IPs: o.IPs}}})
	}
	report(3, "4.4.4.4")
	now = now.Add(onlineIPWindow + time.Second)
	report(1, "1.1.1.1")
	report(2, "2.2.2.2", "3.3.3.3")
	report(4, "2.2.2.2")

	got := s.OnlineElsewhere(1, proxy.Xray, map[uint]bool{1: true})
	if len(got) != 1 || got[0].UserID != 1 || fmt.Sprint(got[0].IPs) != "[2.2.2.2 3.3.3.3]" {
		t.Fatalf("应去重，且不含请求方自己的、过期的和不限设备数的用户: %v", got)
	}
}

// TestConcurrentSync 多个节点同时上报、管理员同时改用户时，流量不丢，也不因数据库加锁而失败
func TestConcurrentSync(t *testing.T) {
	db, err := config.Database{Type: config.SQLite, Path: filepath.Join(t.TempDir(), "test.db")}.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.Plan{}, &model.Setting{}, &model.PlanGroup{}, &model.NodeGroupMember{}, &model.CoreBatch{}, &model.Inbound{}, &model.Certificate{}); err != nil {
		t.Fatal(err)
	}
	users, err := NewUserService(db, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	u, err := users.Create(UserInput{Username: "a", Role: model.RoleUser, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	s := NewCoreSyncService(db, users, NewCoreStatusStore())

	const nodes, rounds = 8, 10
	var wg sync.WaitGroup
	for n := range nodes {
		wg.Go(func() {
			for i := range rounds {
				req := proxy.SyncRequest{Batch: fmt.Sprint(i), Traffic: []proxy.UserTraffic{{UserID: u.ID, Up: 1, Down: 2}}}
				if _, err := s.Sync(uint(n+1), proxy.Xray, req); err != nil {
					t.Errorf("同步: %v", err)
				}
			}
		})
	}
	wg.Go(func() {
		for i := range rounds {
			if _, err := users.Update(0, u.ID, UserInput{Username: "a", Remark: fmt.Sprint(i), Role: model.RoleUser, Enabled: true}); err != nil {
				t.Errorf("修改用户: %v", err)
			}
		}
	})
	wg.Wait()
	var got model.User
	if err := db.First(&got, u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.TrafficUp != nodes*rounds || got.TrafficDown != 2*nodes*rounds {
		t.Fatalf("流量应为 %d/%d，实际 %d/%d", nodes*rounds, 2*nodes*rounds, got.TrafficUp, got.TrafficDown)
	}
}
