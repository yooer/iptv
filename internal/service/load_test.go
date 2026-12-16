//go:build load

package service

// 资源占用压测（不在普通测试里跑）：N 个常驻的极速转发频道，每个按 Mbps 码率收合成的 TS（组播那样每次 1316 字节），
// 跑 Seconds 秒，打印用了几个核、Go 堆和进程 RSS，并写 CPU / 内存剖析文件。
//   go test -tags load -run TestLoad -v ./modules/iptv/internal/service -args -n 50 -mbps 8 -sec 60 -prof /tmp/iptv
import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"strings"
	"syscall"
	"testing"
	"time"

	"iptv/internal/channel"
	"iptv/internal/source"
	"iptv/internal/ts/tsgen"
)

var (
	loadN    = flag.Int("n", 50, "频道数")
	loadMbps = flag.Int("mbps", 8, "每个频道的码率")
	loadSec  = flag.Int("sec", 60, "秒数")
	loadProf = flag.String("prof", "", "剖析文件前缀")
	loadHLS  = flag.Int("hls", 0, "其中多少个频道有人用 HLS 看（每 4 秒取一次播放列表和最新分片）")
)

func cpuTime() time.Duration {
	var ru syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

func rssMB() float64 {
	b, _ := os.ReadFile("/proc/self/status")
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "VmRSS:") {
			var kb float64
			fmt.Sscanf(strings.TrimSpace(l[6:]), "%f", &kb)
			return kb / 1024
		}
	}
	return 0
}

func TestLoad(t *testing.T) {
	// 10 秒的合成码流：每帧 Mbps/25 字节
	g := &tsgen.Gen{FrameSize: *loadMbps * 1000000 / 8 / 25}
	clip := g.Frames(250)
	pull := func(ctx context.Context, _ source.Spec, w func([]byte)) error {
		const pkt = 1316
		perTick := *loadMbps * 1000000 / 8 / 100 // 每 10 毫秒的字节数
		off := 0
		tk := time.NewTicker(10 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-tk.C:
			}
			for n := 0; n < perTick; n += pkt {
				if off+pkt > len(clip) {
					off = 0
				}
				w(clip[off : off+pkt])
				off += pkt
			}
		}
	}
	e := newEnv(t)
	e.s.Pull = pull
	e.s.Policy = channel.DefaultPolicy
	var ids []string
	for i := 0; i < *loadN; i++ {
		in := channelIn(fmt.Sprintf("压测%d", i), "always", fmt.Sprintf("http://x/%d.ts", i))
		in.Fix = true
		id, err := e.s.AddChannel(in)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < *loadHLS && i < len(ids); i++ {
		id := ids[i]
		go func() {
			for ctx.Err() == nil {
				e.s.mu.Lock()
				c := e.s.chans[id]
				e.s.mu.Unlock()
				if c != nil {
					c.touch("10.0.0.9", true, e.s.Now())
					_ = c.seg.Playlist(func(seq uint64) string { return fmt.Sprint(seq) })
				}
				time.Sleep(4 * time.Second)
			}
		}()
	}
	time.Sleep(10 * time.Second) // 预热：分片窗口填满
	runtime.GC()
	if *loadProf != "" {
		f, _ := os.Create(*loadProf + ".cpu")
		pprof.StartCPUProfile(f)
		defer func() { pprof.StopCPUProfile(); f.Close() }()
	}
	c0, w0 := cpuTime(), time.Now()
	time.Sleep(time.Duration(*loadSec) * time.Second)
	c1, w1 := cpuTime(), time.Now()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	t.Logf("频道 %d × %d Mbps，HLS 观看 %d 个：CPU %.2f 核，Go 堆 %.0f MB（HeapInuse），向系统要了 %.0f MB，RSS %.0f MB，分片内存 %d MB",
		*loadN, *loadMbps, *loadHLS, (c1-c0).Seconds()/w1.Sub(w0).Seconds(), float64(ms.HeapInuse)/1e6, float64(ms.Sys)/1e6, rssMB(), e.s.Status(nil).MemBytes>>20)
	if *loadProf != "" {
		f, _ := os.Create(*loadProf + ".heap")
		pprof.WriteHeapProfile(f)
		f.Close()
	}
}
