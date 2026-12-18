package report

import (
	"testing"
	"time"
)

func TestNetSampleRate(t *testing.T) {
	t0 := time.Unix(1000, 0)
	prev := netSample{sent: 1000, recv: 5000, at: t0}

	up, down := netSample{sent: 4000, recv: 5000, at: t0.Add(2 * time.Second)}.rate(prev)
	if up != 1500 || down != 0 {
		t.Fatalf("up=%d down=%d", up, down)
	}
	// 网卡消失或计数回绕，总数变小
	up, down = netSample{sent: 500, recv: 9000, at: t0.Add(2 * time.Second)}.rate(prev)
	if up != 0 || down != 2000 {
		t.Fatalf("up=%d down=%d", up, down)
	}
	// 时钟回拨
	up, down = netSample{sent: 4000, recv: 9000, at: t0}.rate(prev)
	if up != 0 || down != 0 {
		t.Fatalf("up=%d down=%d", up, down)
	}
}
