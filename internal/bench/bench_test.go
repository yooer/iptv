//go:build load

// Package bench 是贴近实际的资源压测（不在普通测试里跑）：N 路上游 m3u8 直播源（每路 Mbps、6 秒分片），
// 网关用真实的拉流（HLS 下载 + 匀速送出）、分发、切片和 5678 输出服务，机顶盒用 HTTP-TS 看每个频道，另有 HLSView 个频道有人用 HLS 看。
// 上游源和观看者在另外的进程里，只统计网关进程的 CPU 和内存。
//
//	go test -tags load -run TestBench -v -timeout 900s ./modules/iptv/internal/bench -args -n 80 -mbps 6 -sec 60 -prof /tmp/bench
package bench

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"iptv/internal/conf"
	"iptv/internal/output"
	"iptv/internal/service"
	"iptv/internal/ts/tsgen"
	"iptv/pkg/modkit"
)

var (
	nChan   = flag.Int("n", 80, "频道数")
	mbps    = flag.Int("mbps", 6, "每路码率")
	sec     = flag.Int("sec", 60, "统计多少秒")
	prof    = flag.String("prof", "", "剖析文件前缀")
	hlsView = flag.Int("hlsview", 10, "有人用 HLS 看的频道数")
	tsView  = flag.Int("tsview", 1, "每个频道的 HTTP-TS 观看者数")
)

const segDur = 6 // 秒

// ---------- 子进程：上游 m3u8 源 ----------

// 3 个 6 秒的分片循环播出，每个频道一个直播窗口（最近 5 片）
func runSource(addr string, rate int) {
	g := &tsgen.Gen{FrameSize: rate * 1000000 / 8 / 25}
	var segs [][]byte
	for i := 0; i < 3; i++ {
		segs = append(segs, g.Frames(25*segDur))
	}
	start := time.Now()
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			seq := int(time.Since(start).Seconds())/segDur + 5
			var b strings.Builder
			fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:%d\n", segDur, seq-5)
			for q := seq - 5; q < seq; q++ {
				fmt.Fprintf(&b, "#EXTINF:%d.000,\n%d.ts\n", segDur, q)
			}
			io.WriteString(w, b.String())
			return
		}
		q, _ := strconv.Atoi(strings.TrimSuffix(filepath.Base(r.URL.Path), ".ts"))
		w.Write(segs[q%3])
	})
	http.ListenAndServe(addr, nil)
}

// ---------- 子进程：机顶盒 ----------

func runViewers(base string, ids []string, perCh, hlsN int) {
	var wg sync.WaitGroup
	for _, id := range ids {
		for k := 0; k < perCh; k++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					resp, err := http.Get(base + "/live/" + id + ".ts")
					if err == nil {
						io.Copy(io.Discard, resp.Body)
						resp.Body.Close()
					}
					time.Sleep(time.Second)
				}
			}()
		}
	}
	for _, id := range ids[:min(hlsN, len(ids))] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			last := ""
			for {
				resp, err := http.Get(base + "/hls/" + id + "/index.m3u8")
				if err == nil {
					b, _ := io.ReadAll(resp.Body)
					resp.Body.Close()
					lines := strings.Fields(string(b))
					if n := len(lines); n > 0 && lines[n-1] != last && strings.HasSuffix(lines[n-1], ".ts") {
						last = lines[n-1]
						if r2, err := http.Get(base + "/hls/" + id + "/" + last); err == nil {
							io.Copy(io.Discard, r2.Body)
							r2.Body.Close()
						}
					}
				}
				time.Sleep(2 * time.Second)
			}
		}()
	}
	wg.Wait()
}

func TestHelper(t *testing.T) {
	switch os.Getenv("BENCH_ROLE") {
	case "src":
		rate, _ := strconv.Atoi(os.Getenv("BENCH_MBPS"))
		runSource(os.Getenv("BENCH_ADDR"), rate)
	case "view":
		n, _ := strconv.Atoi(os.Getenv("BENCH_PER"))
		h, _ := strconv.Atoi(os.Getenv("BENCH_HLS"))
		runViewers(os.Getenv("BENCH_BASE"), strings.Split(os.Getenv("BENCH_IDS"), ","), n, h)
	}
}

// ---------- 网关（本进程） ----------

type router struct{}

func (router) Net(context.Context) (*modkit.NetInfo, error) {
	return &modkit.NetInfo{Seq: 1, LANs: []modkit.NetLAN{{Name: "lan", Bridge: "lo", IP: "127.0.0.1", Mask: "255.0.0.0", Up: true}}}, nil
}
func (router) Wait(ctx context.Context, since uint64) (uint64, error) {
	<-ctx.Done()
	return since, ctx.Err()
}
func (router) SetIfaces(context.Context, modkit.ModIfacesInput) (*modkit.ModIfacesResult, error) {
	return &modkit.ModIfacesResult{}, nil
}
func (router) Ifaces(context.Context) ([]modkit.ModIfaceStatus, error) { return nil, nil }
func (router) McastHTTP(context.Context) (*modkit.McastHTTPInfo, error) {
	return nil, modkit.ErrRouterOld
}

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

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func child(t *testing.T, env ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelper$", "-test.timeout=0")
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	return cmd
}

func TestBench(t *testing.T) {
	src := freePort(t)
	child(t, "BENCH_ROLE=src", "BENCH_ADDR="+src, fmt.Sprint("BENCH_MBPS=", *mbps))
	time.Sleep(500 * time.Millisecond)

	dir := t.TempDir()
	svc := &service.Service{Store: conf.Store{Path: filepath.Join(dir, "config.json")}, Router: router{}}
	if err := svc.Open(); err != nil {
		t.Fatal(err)
	}
	svc.SetLicense(modkit.License{Module: "iptv", Paid: true, Licensed: true})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Run(ctx)
	var ids []string
	for i := 0; i < *nChan; i++ {
		in := conf.ChannelInput{Name: fmt.Sprintf("压测%d", i), Enabled: true, Fast: true, Fix: true, Loop: true, Run: "always",
			Sources: []conf.Source{{URL: fmt.Sprintf("http://%s/c%d/live.m3u8", src, i)}}}
		if err := in.Validate(); err != nil {
			t.Fatal(err)
		}
		id, err := svc.AddChannel(in)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go http.Serve(ln, output.Handler(svc))
	time.Sleep(3 * time.Second)
	child(t, "BENCH_ROLE=view", "BENCH_BASE=http://"+ln.Addr().String(), "BENCH_IDS="+strings.Join(ids, ","),
		fmt.Sprint("BENCH_PER=", *tsView), fmt.Sprint("BENCH_HLS=", *hlsView))
	time.Sleep(20 * time.Second) // 预热：分片窗口填满、观看者都连上
	if *prof != "" {
		f, _ := os.Create(*prof + ".cpu")
		pprof.StartCPUProfile(f)
		defer func() { pprof.StopCPUProfile(); f.Close() }()
	}
	c0, w0 := cpuTime(), time.Now()
	// 每分钟记一次：CPU、RSS、协程数（长时间跑时看有没有慢慢涨）
	lc, lw := c0, w0
	for el := 0; el < *sec; el += 60 {
		time.Sleep(time.Duration(min(60, *sec-el)) * time.Second)
		c, w := cpuTime(), time.Now()
		t.Logf("第 %d 分钟：CPU %.2f 核，RSS %.0f MB，协程 %d", el/60+1, (c-lc).Seconds()/w.Sub(lw).Seconds(), rssMB(), runtime.NumGoroutine())
		lc, lw = c, w
	}
	c1, w1 := cpuTime(), time.Now()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	sum := svc.Status(nil)
	t.Logf("%d 路 m3u8 × %d Mbps，HTTP-TS 观看 %d 个，HLS 观看 %d 个：网关 CPU %.2f 核（%.0f%% 单核），RSS %.0f MB，Go 堆 %.0f MB，"+
		"正常运行 %d 路，观看 %d，输入 %.0f Mbps",
		*nChan, *mbps, *nChan**tsView, *hlsView, (c1-c0).Seconds()/w1.Sub(w0).Seconds(), 100*(c1-c0).Seconds()/w1.Sub(w0).Seconds(),
		rssMB(), float64(ms.HeapInuse)/1e6, sum.Running, sum.Viewers, float64(sum.InBps)/1e6)
	if *prof != "" {
		runtime.GC()
		f, _ := os.Create(*prof + ".heap")
		pprof.WriteHeapProfile(f)
		f.Close()
	}
	if sum.Running < *nChan*9/10 {
		t.Fatal("正常运行的频道太少", sum.Running)
	}
}
