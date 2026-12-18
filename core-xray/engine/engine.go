// Package engine 用 xray-core 实现 core.Engine
package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"

	"github.com/xtls/xray-core/app/dispatcher"
	cserial "github.com/xtls/xray-core/common/serial"
	xcore "github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/infra/conf/serial"
	_ "github.com/xtls/xray-core/main/distro/all"
	xproxy "github.com/xtls/xray-core/proxy"
	"google.golang.org/protobuf/types/known/emptypb"

	"x-ui/core"
	"x-ui/proxy"
)

const baseConfig = `{"log":{"loglevel":"warning","access":"none"},"outbounds":[{"protocol":"freedom"}]}`

// Engine 持有一个一直运行的 Xray 实例，入站在其中动态增删
type Engine struct {
	xray     *xcore.Instance
	inbounds inbound.Manager
	gate     *gate
	running  map[uint]*runningInbound
	// 已启动过的入站数，用来生成不重复的 tag
	started uint64
}

type runningInbound struct {
	spec *inboundSpec
	// 每次重新启动都换新，旧连接因此不会被当作新入站的连接
	tag string
	// 键为 proxy.NodeUser.Key()
	users map[string]proxy.NodeUser
}

var _ core.Engine = (*Engine)(nil)

func New(l *core.Limiter) (*Engine, error) {
	c, err := serial.DecodeJSONConfig(bytes.NewReader([]byte(baseConfig)))
	if err != nil {
		return nil, err
	}
	cfg, err := c.Build()
	if err != nil {
		return nil, err
	}
	original := cserial.ToTypedMessage(&dispatcher.Config{}).Type
	i := slices.IndexFunc(cfg.App, func(a *cserial.TypedMessage) bool { return a.Type == original })
	if i < 0 {
		return nil, errors.New("Xray 配置中没有默认分发器")
	}
	cfg.App[i] = cserial.ToTypedMessage(&emptypb.Empty{})

	g := newGate(l)
	x, err := xcore.NewWithContext(context.WithValue(context.Background(), gateKey{}, g), cfg)
	if err != nil {
		return nil, err
	}
	if err := x.Start(); err != nil {
		return nil, err
	}
	return &Engine{
		xray: x, gate: g, running: make(map[uint]*runningInbound),
		inbounds: x.GetFeature(inbound.ManagerType()).(inbound.Manager),
	}, nil
}

func (e *Engine) Apply(cfg proxy.NodeConfig) map[uint]error {
	errs := make(map[uint]error)
	want := make(map[uint]*inboundSpec)
	users := make(map[string]proxy.NodeUser, len(cfg.Users))
	for _, u := range cfg.Users {
		users[u.Key()] = u
	}
	if len(users) > 0 {
		for _, in := range cfg.Inbounds {
			spec, err := newInboundSpec(in, cfg.Certificates)
			if err != nil {
				errs[in.ID] = err
				continue
			}
			want[in.ID] = spec
		}
	}
	// 先全部停完再启动，入站之间才能互换端口
	for id, r := range e.running {
		if spec := want[id]; spec == nil || !spec.equal(r.spec) {
			e.stop(r)
			delete(e.running, id)
		}
	}
	for id, spec := range want {
		var err error
		if r := e.running[id]; r != nil {
			err = e.updateUsers(r, users)
		} else {
			e.started++
			r = &runningInbound{spec: spec, tag: fmt.Sprintf("in-%d-%d", id, e.started), users: users}
			e.gate.open(r.tag)
			e.running[id] = r
			err = e.listen(r)
		}
		if err != nil {
			e.gate.close(e.running[id].tag)
			delete(e.running, id)
			errs[id] = err
		}
	}
	return errs
}

// listen 按 r 的配置和用户启动入站
func (e *Engine) listen(r *runningInbound) error {
	if err := r.spec.checkPort(); err != nil {
		return err
	}
	cfg, err := r.spec.build(r.tag, slices.Collect(maps.Values(r.users)))
	if err != nil {
		return err
	}
	if err := xcore.AddInboundHandler(e.xray, cfg); err != nil {
		e.unlisten(r) // 启动失败的入站仍留在管理器里
		return err
	}
	return nil
}

// unlisten 停止监听，已有连接不受影响
func (e *Engine) unlisten(r *runningInbound) {
	if err := e.inbounds.RemoveHandler(context.Background(), r.tag); err != nil {
		log.Printf("停止入站 %s: %v", r.tag, err)
	}
	if r.spec.http3() {
		if err := listening.release(r.spec.In.Port); err != nil {
			log.Printf("释放入站 %s 的端口: %v", r.tag, err)
		}
	}
}

func (e *Engine) stop(r *runningInbound) {
	e.unlisten(r)
	e.gate.close(r.tag)
}

// updateUsers 把运行中入站的用户换成 users，不影响仍在列表中的用户的连接
func (e *Engine) updateUsers(r *runningInbound, users map[string]proxy.NodeUser) error {
	old := r.users
	r.users = users
	var added []proxy.NodeUser
	var removed []string
	for key, u := range users {
		if _, ok := old[key]; !ok {
			added = append(added, u)
		}
	}
	for key := range old {
		if _, ok := users[key]; !ok {
			removed = append(removed, key)
		}
	}
	if len(added) == 0 && len(removed) == 0 {
		return nil
	}
	if !r.spec.userListFrozen() {
		err := e.patchUsers(r, added, removed)
		if err == nil {
			return nil
		}
		log.Printf("入站 %s 增删用户失败，重新启动: %v", r.tag, err)
	}
	e.unlisten(r)
	return e.listen(r)
}

func (e *Engine) patchUsers(r *runningInbound, added []proxy.NodeUser, removed []string) error {
	ctx := context.Background()
	h, err := e.inbounds.GetHandler(ctx, r.tag)
	if err != nil {
		return err
	}
	gi, ok := h.(xproxy.GetInbound)
	if !ok {
		return fmt.Errorf("%T 不提供入站对象", h)
	}
	manager, ok := gi.GetInbound().(xproxy.UserManager)
	if !ok {
		return fmt.Errorf("%T 不支持增删用户", gi.GetInbound())
	}
	for _, key := range removed {
		if err := manager.RemoveUser(ctx, key); err != nil {
			return err
		}
	}
	if len(added) == 0 {
		return nil
	}
	list, err := r.spec.xrayUsers(r.tag, added)
	if err != nil {
		return err
	}
	for _, u := range list {
		mu, err := u.ToMemoryUser()
		if err != nil {
			return err
		}
		if err := manager.AddUser(ctx, mu); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) Close() error {
	for id, r := range e.running {
		e.stop(r)
		delete(e.running, id)
	}
	return e.xray.Close()
}
