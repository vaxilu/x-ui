package service

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestNodeInputNormalize(t *testing.T) {
	got, err := NodeInput{Name: " 东京 ", Address: "\tx\n", Remark: " r ", GroupIDs: []uint{3, 1, 3, 2, 1}}.normalize()
	want := NodeInput{Name: "东京", Address: "x", Remark: "r", GroupIDs: []uint{1, 2, 3}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("去除首尾空白、分组去重排序: %+v %v", got, err)
	}
	if _, err := (NodeInput{Name: strings.Repeat("节", 255), Address: "x"}).normalize(); err != nil {
		t.Fatalf("255 个字符应合法: %v", err)
	}
	for name, in := range map[string]NodeInput{
		"名称为空":       {Address: "x"},
		"名称只有空白":     {Name: "  ", Address: "x"},
		"地址为空":       {Name: "x"},
		"名称 256 个字符": {Name: strings.Repeat("节", 256), Address: "x"},
		"备注 256 个字符": {Name: "x", Address: "x", Remark: strings.Repeat("a", 256)},
	} {
		if _, err := in.normalize(); !errors.Is(err, ErrNodeInvalid) {
			t.Fatalf("%s: 期望 ErrNodeInvalid，得到 %v", name, err)
		}
	}
}

func TestNodeStatusOnlineWindow(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := NewNodeStatusStore()
	s.now = func() time.Time { return now }

	if _, _, ok := s.Get(1); ok {
		t.Fatal("未上报的节点不应有状态")
	}
	s.Report(1, "0.1.0", false, SystemStatus{CPU: 1})

	now = now.Add(nodeOnlineWindow)
	if _, online, _ := s.Get(1); !online {
		t.Fatal("恰好到窗口上限应仍在线")
	}
	now = now.Add(time.Second)
	if st, online, ok := s.Get(1); online || !ok || st.ServerVersion != "0.1.0" {
		t.Fatalf("超过窗口应离线但保留最后上报: online=%v ok=%v %+v", online, ok, st)
	}
	s.Delete(1)
	if _, _, ok := s.Get(1); ok {
		t.Fatal("删除后不应有状态")
	}
}
