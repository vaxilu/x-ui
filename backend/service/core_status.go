package service

import (
	"net/netip"
	"slices"
	"sync"
	"time"

	"x-ui/proxy"
)

const (
	// coreOnlineWindow 是判定内核在线的最长同步间隔，大于内核失败重试的最长间隔
	coreOnlineWindow = 90 * time.Second
	// onlineIPWindow 是内核上报的在线 IP 的有效期，为三个同步周期
	onlineIPWindow = 30 * time.Second
)

// CoreStatus 是一个内核最近一次同步的内容
type CoreStatus struct {
	Version  string
	SyncedAt time.Time
	Online   []proxy.UserOnline
	Errors   []proxy.InboundError
}

type coreKey struct {
	nodeID uint
	core   proxy.Core
}

// CoreStatusStore 保存各内核最近一次同步的内容，只在内存中，面板重启后清空
type CoreStatusStore struct {
	mu  sync.RWMutex
	m   map[coreKey]CoreStatus
	now func() time.Time
}

func NewCoreStatusStore() *CoreStatusStore {
	return &CoreStatusStore{m: make(map[coreKey]CoreStatus), now: time.Now}
}

func (s *CoreStatusStore) Report(nodeID uint, core proxy.Core, st CoreStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.SyncedAt = s.now()
	s.m[coreKey{nodeID, core}] = st
}

// Get 返回内核最近一次同步的内容及当前是否在线；面板启动后没同步过时 ok 为 false
func (s *CoreStatusStore) Get(nodeID uint, core proxy.Core) (st CoreStatus, online, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st, ok = s.m[coreKey{nodeID, core}]
	return st, ok && s.now().Sub(st.SyncedAt) <= coreOnlineWindow, ok
}

func (s *CoreStatusStore) Delete(nodeID uint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.m {
		if k.nodeID == nodeID {
			delete(s.m, k)
		}
	}
}

// OnlineElsewhere 返回 userIDs 中各用户在除（nodeID，core）以外的内核上的在线 IP，已去重
func (s *CoreStatusStore) OnlineElsewhere(nodeID uint, core proxy.Core, userIDs map[uint]bool) []proxy.UserOnline {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ips := make(map[uint][]netip.Addr)
	for k, st := range s.m {
		if k == (coreKey{nodeID, core}) || s.now().Sub(st.SyncedAt) > onlineIPWindow {
			continue
		}
		for _, o := range st.Online {
			if userIDs[o.UserID] {
				ips[o.UserID] = append(ips[o.UserID], o.IPs...)
			}
		}
	}
	out := make([]proxy.UserOnline, 0, len(ips))
	for id, list := range ips {
		slices.SortFunc(list, netip.Addr.Compare)
		out = append(out, proxy.UserOnline{UserID: id, IPs: slices.Compact(list)})
	}
	return out
}
