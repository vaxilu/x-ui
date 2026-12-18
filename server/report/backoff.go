package report

import "time"

// Backoff 是指数退避：第一次返回 Min，之后每次翻倍，不超过 Max
type Backoff struct {
	Min, Max time.Duration
	cur      time.Duration
}

func (b *Backoff) Next() time.Duration {
	if b.cur == 0 {
		b.cur = b.Min
	} else {
		b.cur = min(b.cur*2, b.Max)
	}
	return b.cur
}

func (b *Backoff) Reset() {
	b.cur = 0
}
