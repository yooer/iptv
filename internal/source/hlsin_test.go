package source

import (
	"context"
	"testing"
	"time"
)

// m3u8 源的分片按时长分小块均匀送出，不一次塞给分发器。
func TestPace(t *testing.T) {
	q := make(chan pacedSeg, 4)
	data := make([]byte, 188*1000)
	q <- pacedSeg{data, 500 * time.Millisecond}
	close(q)
	var writes, total int
	var first, last time.Time
	start := time.Now()
	pace(context.Background(), q, func(b []byte) {
		if writes == 0 {
			first = time.Now()
		}
		writes++
		total += len(b)
		last = time.Now()
	})
	if total != len(data) {
		t.Fatal("数据不全", total)
	}
	if writes < 8 {
		t.Fatal("应分成多块送出", writes)
	}
	if d := last.Sub(first); d < 400*time.Millisecond || d > 600*time.Millisecond {
		t.Fatal("应在大约分片时长内送完", d)
	}
	if first.Sub(start) > 50*time.Millisecond {
		t.Fatal("第一块应马上送出")
	}
}

// 积压多时直接送出，追上进度。
func TestPaceCatchUp(t *testing.T) {
	q := make(chan pacedSeg, 4)
	for i := 0; i < 4; i++ {
		q <- pacedSeg{make([]byte, 188*100), time.Second}
	}
	close(q)
	start := time.Now()
	total := 0
	pace(context.Background(), q, func(b []byte) { total += len(b) })
	if total != 4*188*100 {
		t.Fatal(total)
	}
	// 积压 3 个时第一个直接送；后面的按一半时长：0 + 0.5 + 0.5(积压 1 个时) + 0.97 左右
	if d := time.Since(start); d > 2500*time.Millisecond {
		t.Fatal("积压时应加快", d)
	}
}

func TestPaceCancel(t *testing.T) {
	q := make(chan pacedSeg, 1)
	q <- pacedSeg{make([]byte, 188*1000), 10 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { pace(ctx, q, func([]byte) {}); close(done) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("取消后应马上退出")
	}
}
