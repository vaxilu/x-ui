package service

import (
	"sync"
	"time"
)

// nodeOnlineWindow 是判定在线的最长上报间隔，留足余量，节点短暂断网或面板重启时不会显示离线
const nodeOnlineWindow = 90 * time.Second

type SystemStatus struct {
	CPU       float64 `json:"cpu"`
	MemUsed   uint64  `json:"mem_used"`
	MemTotal  uint64  `json:"mem_total"`
	DiskUsed  uint64  `json:"disk_used"`
	DiskTotal uint64  `json:"disk_total"`
	NetUp     uint64  `json:"net_up"`
	NetDown   uint64  `json:"net_down"`
	Uptime    uint64  `json:"uptime"`
}

type NodeStatus struct {
	ServerVersion string
	// 节点最近一次更新服务端或内核失败
	UpdateFailed bool
	ReportedAt   time.Time
	System       SystemStatus
}

func (st NodeStatus) Online(now time.Time) bool {
	return now.Sub(st.ReportedAt) <= nodeOnlineWindow
}

// NodeStatusStore 保存各节点最近一次上报，只在内存中，面板重启后清空
type NodeStatusStore struct {
	mu  sync.RWMutex
	m   map[uint]NodeStatus
	now func() time.Time
}

func NewNodeStatusStore() *NodeStatusStore {
	return &NodeStatusStore{m: make(map[uint]NodeStatus), now: time.Now}
}

func (s *NodeStatusStore) Report(id uint, version string, updateFailed bool, sys SystemStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[id] = NodeStatus{ServerVersion: version, UpdateFailed: updateFailed, ReportedAt: s.now(), System: sys}
}

// Get 返回节点最近一次上报及当前是否在线；面板启动后没收到过上报时 ok 为 false
func (s *NodeStatusStore) Get(id uint) (st NodeStatus, online, ok bool) {
	s.mu.RLock()
	st, ok = s.m[id]
	s.mu.RUnlock()
	return st, ok && st.Online(s.now()), ok
}

func (s *NodeStatusStore) Delete(id uint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, id)
}
