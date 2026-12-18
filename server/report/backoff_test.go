package report

import (
	"testing"
	"time"
)

func TestBackoff(t *testing.T) {
	b := Backoff{Min: 5 * time.Second, Max: time.Minute}
	for i, want := range []time.Duration{5, 10, 20, 40, 60, 60} {
		if got := b.Next(); got != want*time.Second {
			t.Fatalf("第 %d 次: %v，应为 %vs", i+1, got, want)
		}
	}
	b.Reset()
	if got := b.Next(); got != 5*time.Second {
		t.Fatalf("复位后应从 Min 开始，实际 %v", got)
	}
}
