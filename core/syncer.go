package core

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"maps"
	"os"
	"slices"
	"time"

	"x-ui/proxy"
)

const (
	syncInterval = 10 * time.Second
	// 节点服务端在发出退出信号 10 秒后强制结束内核，最后一次上报要在此之前完成
	flushTimeout = 5 * time.Second
)

// appliedConfig 是正在运行的配置，也是缓存文件的内容
type appliedConfig struct {
	Revision string           `json:"revision"`
	Config   proxy.NodeConfig `json:"config"`
}

// trafficBatch 是一批已取出、还没有被面板确认的流量
type trafficBatch struct {
	id      string
	traffic []proxy.UserTraffic
}

// syncer 定时与面板同步，并把配置交给 Engine
type syncer struct {
	client    *client
	engine    Engine
	limiter   *Limiter
	version   string
	cachePath string

	applied appliedConfig
	errs    []proxy.InboundError
	pending *trafficBatch
	// 上次失败后的等待时长，成功后清零
	delay time.Duration
	// ok 表示上一次同步成功，只在恢复时打日志，避免每个周期刷一行
	ok bool
	// sleep 等待 d 或 ctx 结束，ctx 结束时返回错误；测试中替换以跳过真实等待
	sleep func(ctx context.Context, d time.Duration) error
}

func newSyncer(c *client, e Engine, l *Limiter, version, cachePath string) *syncer {
	return &syncer{client: c, engine: e, limiter: l, version: version, cachePath: cachePath, sleep: sleep}
}

// run 先按缓存运行，再立即同步一次，之后按周期或退避间隔继续，直到 ctx 结束
func (s *syncer) run(ctx context.Context) {
	s.loadCache()
	for {
		err := s.sync(ctx)
		if ctx.Err() != nil || s.sleep(ctx, s.next(err)) != nil {
			return
		}
	}
}

// sync 上报一次，并应用面板返回的配置
func (s *syncer) sync(ctx context.Context) error {
	resp, err := s.report(ctx, s.limiter.Online())
	if errors.Is(err, errUnauthorized) {
		s.reset()
	}
	if err != nil {
		return err
	}
	if resp.Config != nil {
		s.applied = appliedConfig{Revision: resp.Revision, Config: *resp.Config}
		s.apply()
		s.saveCache()
	} else if len(s.errs) > 0 {
		// 端口被占用这类失败可能已经恢复
		s.apply()
	}
	s.limiter.SetRemote(resp.Online)
	return nil
}

// report 上报流量和在线 IP。未确认的流量保持原样重发，期间新产生的留到下一批
func (s *syncer) report(ctx context.Context, online []proxy.UserOnline) (proxy.SyncResponse, error) {
	if s.pending == nil {
		if traffic := s.limiter.TakeTraffic(); len(traffic) > 0 {
			s.pending = &trafficBatch{id: rand.Text(), traffic: traffic}
		}
	}
	req := proxy.SyncRequest{Version: s.version, Revision: s.applied.Revision, Online: online, Errors: s.errs}
	if s.pending != nil {
		req.Batch, req.Traffic = s.pending.id, s.pending.traffic
	}
	resp, err := s.client.sync(ctx, req)
	if err == nil || errors.Is(err, errBadRequest) {
		s.pending = nil
	}
	return resp, err
}

// flush 在退出前上报剩余流量：先重发未确认的一批，再发期间新产生的
func (s *syncer) flush() error {
	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	defer cancel()
	retry := s.pending != nil
	_, err := s.report(ctx, nil)
	if err == nil && retry {
		_, err = s.report(ctx, nil)
	}
	return err
}

func (s *syncer) apply() {
	s.limiter.Update(s.applied.Config.Users)
	failed := s.engine.Apply(s.applied.Config)
	errs := make([]proxy.InboundError, 0, len(failed))
	for _, id := range slices.Sorted(maps.Keys(failed)) {
		errs = append(errs, proxy.InboundError{InboundID: id, Msg: failed[id].Error()})
	}
	if !slices.Equal(errs, s.errs) {
		for _, e := range errs {
			log.Printf("入站 %d 启动失败: %s", e.InboundID, e.Msg)
		}
	}
	s.errs = errs
}

// reset 在令牌失效后停止全部入站并删除缓存，重启后也不会再按旧配置运行
func (s *syncer) reset() {
	if err := os.Remove(s.cachePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("删除配置缓存: %v", err)
	}
	if s.applied.Revision == "" {
		return
	}
	s.applied = appliedConfig{}
	s.apply()
	log.Print("已停止全部入站")
}

func (s *syncer) loadCache() {
	b, err := os.ReadFile(s.cachePath)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var c appliedConfig
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil {
		log.Printf("读取配置缓存，忽略: %v", err)
		return
	}
	s.applied = c
	s.apply()
}

// saveCache 先写临时文件再改名，中途退出不会留下半个文件；内容含私钥和用户凭据
func (s *syncer) saveCache() {
	b, err := json.Marshal(s.applied)
	if err == nil {
		tmp := s.cachePath + ".tmp"
		if err = os.WriteFile(tmp, b, 0o600); err == nil {
			err = os.Rename(tmp, s.cachePath)
		}
	}
	if err != nil {
		log.Printf("写入配置缓存: %v", err)
	}
}

// next 根据本次同步结果返回距下次同步的等待时长
func (s *syncer) next(err error) time.Duration {
	switch {
	case err == nil:
		if !s.ok {
			log.Print("同步成功")
		}
		s.ok, s.delay = true, 0
		return syncInterval
	case errors.Is(err, errBadRequest):
		s.ok, s.delay = false, 0
		log.Printf("同步失败: %v", err)
		return syncInterval
	case errors.Is(err, errUnauthorized):
		s.delay = min(cmp.Or(s.delay*2, 30*time.Second), 10*time.Minute)
	default:
		s.delay = min(cmp.Or(s.delay*2, 5*time.Second), time.Minute)
	}
	s.ok = false
	log.Printf("同步失败，%v 后重试: %v", s.delay, err)
	return s.delay
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
