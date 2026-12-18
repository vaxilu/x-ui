// Package report 定时采集系统状态并上报给面板
package report

import (
	"context"
	"errors"
	"log"
	"time"

	"x-ui/proxy"
	"x-ui/server/panel"
)

const interval = 3 * time.Second

// Updater 把服务端和内核换成面板要求的版本
type Updater interface {
	SetTarget(proxy.ReportResponse)
	Failed() bool
}

type Reporter struct {
	client    *panel.Client
	updater   Updater
	version   string
	collector Collector
	// authBackoff 用于令牌无效（401），netBackoff 用于网络错误和 5xx
	authBackoff Backoff
	netBackoff  Backoff
	// ok 表示上一次上报成功，只在恢复成功时打日志，避免每个周期刷一行
	ok bool
	// sleep 等待 d 或 ctx 结束，ctx 结束时返回错误；测试中替换以跳过真实等待
	sleep func(ctx context.Context, d time.Duration) error
}

func New(client *panel.Client, version string, updater Updater) *Reporter {
	return &Reporter{
		client:      client,
		updater:     updater,
		version:     version,
		authBackoff: Backoff{Min: 30 * time.Second, Max: 10 * time.Minute},
		netBackoff:  Backoff{Min: 5 * time.Second, Max: time.Minute},
		sleep:       sleep,
	}
}

// Run 立即上报一次，之后按周期或退避间隔继续，直到 ctx 结束
func (r *Reporter) Run(ctx context.Context) {
	for {
		err := r.report(ctx)
		if ctx.Err() != nil {
			return
		}
		if r.sleep(ctx, r.next(err)) != nil {
			return
		}
	}
}

func (r *Reporter) report(ctx context.Context) error {
	sys, err := r.collector.Collect()
	if err != nil {
		log.Printf("采集系统状态出错，出错的项按 0 上报: %v", err)
	}
	resp, err := r.client.Report(ctx, panel.Report{ServerVersion: r.version, UpdateFailed: r.updater.Failed(), System: sys})
	if err == nil {
		r.updater.SetTarget(resp)
	}
	return err
}

// next 根据本次上报结果更新退避状态，返回距下次上报的等待时长
func (r *Reporter) next(err error) time.Duration {
	switch {
	case err == nil:
		if !r.ok {
			log.Print("上报成功")
		}
		r.ok = true
		r.authBackoff.Reset()
		r.netBackoff.Reset()
		return interval
	case errors.Is(err, panel.ErrBadRequest):
		// 面板可达且令牌有效，问题在上报内容，退避无助于恢复
		r.ok = false
		r.authBackoff.Reset()
		r.netBackoff.Reset()
		log.Printf("上报失败: %v", err)
		return interval
	case errors.Is(err, panel.ErrUnauthorized):
		r.ok = false
		d := r.authBackoff.Next()
		log.Printf("%v，%v 后重试，请检查 server.conf 中的 token", err, d)
		return d
	default:
		r.ok = false
		d := r.netBackoff.Next()
		log.Printf("上报失败，%v 后重试: %v", d, err)
		return d
	}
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
