package core

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"

	"x-ui/proxy"
)

var (
	ErrUnknownUser    = errors.New("用户不可用")
	ErrTooManyDevices = errors.New("设备数超出上限")
)

// onlineWindow 是来源 IP 最后一次有流量后仍算在线的时长
const onlineWindow = 60 * time.Second

// minBurst 保证低速用户每次也能放行一个常见大小的数据块
const minBurst = 16 << 10

// Limiter 按用户限速、限设备数并统计流量，可并发使用
type Limiter struct {
	now func() time.Time
	mu  sync.Mutex
	// 键为 proxy.NodeUser.Key()
	users map[string]*user
	// 已移出配置但可能还有流量没取走的用户
	removed map[*user]struct{}
}

type user struct {
	id          uint
	speedMbps   uint
	deviceLimit uint
	up, down    meter
	devices     map[netip.Addr]*device
	// 在其他节点和其他内核上的在线 IP
	remote   []netip.Addr
	sessions map[*Session]struct{}
}

// meter 是一个方向上的流量计数和限速，limiter 为 nil 表示不限
type meter struct {
	bytes   atomic.Int64
	limiter atomic.Pointer[rate.Limiter]
}

// device 是一个来源 IP，由该 IP 上的所有连接共用
type device struct {
	lastActive atomic.Int64 // Unix 纳秒
	sessions   int
}

// Session 是一条已通过检查的连接
type Session struct {
	l    *Limiter
	u    *user
	ip   netip.Addr
	dev  *device
	kick func()
}

func NewLimiter() *Limiter {
	return &Limiter{now: time.Now, users: make(map[string]*user), removed: make(map[*user]struct{})}
}

// Update 换成新的用户列表，断开不在列表中的用户和已重置凭据的用户的连接
func (l *Limiter) Update(users []proxy.NodeUser) {
	var kicks []func()
	l.mu.Lock()
	next := make(map[string]*user, len(users))
	for _, nu := range users {
		key := nu.Key()
		u := l.users[key]
		if u == nil {
			u = &user{id: nu.ID, devices: make(map[netip.Addr]*device), sessions: make(map[*Session]struct{})}
		}
		u.setLimits(nu)
		next[key] = u
	}
	for key, u := range l.users {
		if next[key] == nil {
			l.removed[u] = struct{}{}
			for s := range u.sessions {
				kicks = append(kicks, s.kick)
			}
		}
	}
	l.users = next
	l.mu.Unlock()
	for _, kick := range kicks {
		kick()
	}
}

func (u *user) setLimits(nu proxy.NodeUser) {
	u.deviceLimit = nu.DeviceLimit
	if u.speedMbps == nu.SpeedMbps {
		return
	}
	u.speedMbps = nu.SpeedMbps
	u.up.setSpeed(nu.SpeedMbps)
	u.down.setSpeed(nu.SpeedMbps)
}

func (m *meter) setSpeed(mbps uint) {
	if mbps == 0 {
		m.limiter.Store(nil)
		return
	}
	bytesPerSec := float64(mbps) * 1e6 / 8
	m.limiter.Store(rate.NewLimiter(rate.Limit(bytesPerSec), max(int(bytesPerSec/10), minBurst)))
}

// SetRemote 更新各用户在其他节点和其他内核上的在线 IP，没有列出的用户视为没有
func (l *Limiter) SetRemote(online []proxy.UserOnline) {
	byID := make(map[uint][]netip.Addr, len(online))
	for _, o := range online {
		byID[o.UserID] = o.IPs
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, u := range l.users {
		u.remote = byID[u.id]
	}
}

// Accept 在认证出用户、开始转发前调用，key 为 proxy.NodeUser.Key()。用户不在当前配置中、
// 凭据已重置或设备数超出名额时返回错误，内核应关闭连接。之后用户被移出配置时，Limiter 调用 kick 断开这条连接
func (l *Limiter) Accept(key string, src netip.Addr, kick func()) (*Session, error) {
	src = src.Unmap().WithZone("")
	l.mu.Lock()
	defer l.mu.Unlock()
	u := l.users[key]
	if u == nil {
		return nil, ErrUnknownUser
	}
	if !u.hasSlot(src, l.now()) {
		return nil, ErrTooManyDevices
	}
	dev := u.devices[src]
	if dev == nil {
		dev = &device{}
		u.devices[src] = dev
	}
	dev.lastActive.Store(l.now().UnixNano())
	dev.sessions++
	s := &Session{l: l, u: u, ip: src, dev: dev, kick: kick}
	u.sessions[s] = struct{}{}
	return s, nil
}

// hasSlot 判断 ip 能否使用，已在线的 IP 总是可以
func (u *user) hasSlot(ip netip.Addr, now time.Time) bool {
	if u.deviceLimit == 0 {
		return true
	}
	online := u.online(now)
	if slices.Contains(online, ip) || slices.Contains(u.remote, ip) {
		return true
	}
	count := uint(len(online))
	for _, r := range u.remote {
		if !slices.Contains(online, r) {
			count++
		}
	}
	return count < u.deviceLimit
}

// online 返回本内核上的在线 IP，并清掉已离线且没有连接的
func (u *user) online(now time.Time) []netip.Addr {
	var ips []netip.Addr
	for ip, d := range u.devices {
		switch {
		case now.UnixNano()-d.lastActive.Load() <= int64(onlineWindow):
			ips = append(ips, ip)
		case d.sessions == 0:
			delete(u.devices, ip)
		}
	}
	return ips
}

// Online 返回各用户在本内核上的在线 IP，不含没有在线 IP 的用户
func (l *Limiter) Online() []proxy.UserOnline {
	now := l.now()
	var out []proxy.UserOnline
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, u := range l.users {
		if ips := u.online(now); len(ips) > 0 {
			out = append(out, proxy.UserOnline{UserID: u.id, IPs: ips})
		}
	}
	return out
}

// TakeTraffic 取走上次调用以来的流量，按用户 ID 升序，不含没有流量的用户
func (l *Limiter) TakeTraffic() []proxy.UserTraffic {
	byID := make(map[uint]proxy.UserTraffic)
	take := func(u *user) {
		t := byID[u.id]
		t.UserID = u.id
		t.Up += u.up.bytes.Swap(0)
		t.Down += u.down.bytes.Swap(0)
		byID[u.id] = t
	}
	l.mu.Lock()
	for _, u := range l.users {
		take(u)
	}
	for u := range l.removed {
		take(u)
		if len(u.sessions) == 0 {
			delete(l.removed, u)
		}
	}
	l.mu.Unlock()

	var out []proxy.UserTraffic
	for _, t := range byID {
		if t.Up > 0 || t.Down > 0 {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b proxy.UserTraffic) int { return cmp.Compare(a.UserID, b.UserID) })
	return out
}

// Up 在转发客户端发来的 n 字节前调用：计入流量，超出限速时阻塞，直到可以发送或 ctx 结束
func (s *Session) Up(ctx context.Context, n int) error {
	return s.pass(ctx, &s.u.up, n)
}

// Down 在向客户端转发 n 字节前调用，行为同 Up
func (s *Session) Down(ctx context.Context, n int) error {
	return s.pass(ctx, &s.u.down, n)
}

func (s *Session) pass(ctx context.Context, m *meter, n int) error {
	m.bytes.Add(int64(n))
	s.dev.lastActive.Store(s.l.now().UnixNano())
	l := m.limiter.Load()
	if l == nil {
		return nil
	}
	// WaitN 一次不能超过桶容量
	for n > 0 {
		k := min(n, l.Burst())
		if err := l.WaitN(ctx, k); err != nil {
			return err
		}
		n -= k
	}
	return nil
}

// Close 在连接结束时调用一次
func (s *Session) Close() {
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	delete(s.u.sessions, s)
	s.dev.sessions--
}
