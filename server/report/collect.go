package report

import (
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"

	"x-ui/server/panel"
)

// Collector 采集系统状态；CPU 和网速是相邻两次 Collect 之间的平均值
type Collector struct {
	lastNet netSample
}

// netSample 是某一时刻所有非回环网卡的累计字节数，at 为零值表示还没有采样过
type netSample struct {
	sent, recv uint64
	at         time.Time
}

// Collect 尽量采集所有字段，某项失败时该项为 0，错误合并返回
func (c *Collector) Collect() (panel.System, error) {
	var s panel.System
	var errs []error

	// interval 为 0 时 gopsutil 与上一次调用（首次为进程启动时）比较
	if p, err := cpu.Percent(0, false); err != nil {
		errs = append(errs, fmt.Errorf("CPU: %w", err))
	} else if len(p) > 0 {
		s.CPU = p[0]
	}
	if m, err := mem.VirtualMemory(); err != nil {
		errs = append(errs, fmt.Errorf("内存: %w", err))
	} else {
		s.MemUsed, s.MemTotal = m.Used, m.Total
	}
	if d, err := disk.Usage("/"); err != nil {
		errs = append(errs, fmt.Errorf("磁盘: %w", err))
	} else {
		s.DiskUsed, s.DiskTotal = d.Used, d.Total
	}
	if u, err := host.Uptime(); err != nil {
		errs = append(errs, fmt.Errorf("运行时长: %w", err))
	} else {
		s.Uptime = u
	}
	if n, err := c.sampleNet(); err != nil {
		errs = append(errs, fmt.Errorf("网卡: %w", err))
	} else {
		if !c.lastNet.at.IsZero() {
			s.NetUp, s.NetDown = n.rate(c.lastNet)
		}
		c.lastNet = n
	}
	return s, errors.Join(errs...)
}

func (c *Collector) sampleNet() (netSample, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return netSample{}, err
	}
	loopback := make(map[string]bool)
	for _, i := range ifaces {
		if i.Flags&net.FlagLoopback != 0 {
			loopback[i.Name] = true
		}
	}
	counters, err := psnet.IOCounters(true)
	if err != nil {
		return netSample{}, err
	}
	n := netSample{at: time.Now()}
	for _, ct := range counters {
		if !loopback[ct.Name] {
			n.sent += ct.BytesSent
			n.recv += ct.BytesRecv
		}
	}
	return n, nil
}

// rate 返回从 prev 到 n 的上传、下载速度（字节每秒）；计数回绕或网卡消失使总数变小时该项为 0
func (n netSample) rate(prev netSample) (up, down uint64) {
	secs := n.at.Sub(prev.at).Seconds()
	if secs <= 0 {
		return 0, 0
	}
	perSec := func(cur, last uint64) uint64 {
		if cur < last {
			return 0
		}
		return uint64(float64(cur-last) / secs)
	}
	return perSec(n.sent, prev.sent), perSec(n.recv, prev.recv)
}
