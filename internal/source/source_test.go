package source

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in   string
		kind Kind
		ok   bool
	}{
		{"udp://239.1.1.1:5000", KindUDP, true},
		{"udp://@239.1.1.1:5000", KindUDP, true},
		{"rtp://239.3.1.129:8000", KindUDP, true},
		{"rtp://10.0.0.1@232.1.1.1:5000", KindUDP, true},
		{"rtp://10.0.0.1@10.0.0.2:5000", "", false}, // SSM 必须是组播
		{"udp://239.1.1.1", "", false},
		{"udp://239.1.1.1:70000", "", false},
		{"http://a.com/live/1.ts", KindHTTP, true},
		{"https://a.com/live/1.M3U8?x=1", KindHLS, true},
		{"ftp://a.com/x", "", false},
		{"cctv1", "", false},
	}
	for _, c := range cases {
		k, a, err := Parse(c.in)
		if (err == nil) != c.ok || k != c.kind {
			t.Errorf("%s: %v %v", c.in, k, err)
		}
		if c.in == "rtp://10.0.0.1@232.1.1.1:5000" && (a.Source.String() != "10.0.0.1" || a.Group.String() != "232.1.1.1" || a.Port != 5000) {
			t.Error(a)
		}
	}
}

// collect 收集 Pull 交出的数据。
type collect struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *collect) w(b []byte) { c.mu.Lock(); c.buf.Write(b); c.mu.Unlock() }
func (c *collect) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

func TestHTTPStreamAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("abc"))
		w.(http.Flusher).Flush()
		<-r.Context().Done() // 之后不再发数据
	}))
	defer srv.Close()
	var c collect
	start := time.Now()
	err := Pull(context.Background(), Spec{URL: srv.URL + "/live.ts", Timeout: 300 * time.Millisecond}, c.w)
	if !errors.Is(err, ErrNoData) || c.String() != "abc" {
		t.Fatal(err, c.String())
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("超时判断太慢")
	}
	// 取消时返回 ctx 错误
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := Pull(ctx, Spec{URL: srv.URL + "/live.ts", Timeout: 5 * time.Second}, c.w); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestHTTPStatusAndRedirect(t *testing.T) {
	var hitsA atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) {
		hitsA.Add(1)
		http.Redirect(w, r, "/b", http.StatusFound)
	})
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("data")) }) // 发完就断开
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	mux.HandleFunc("/404", http.NotFound)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var c collect
	if err := Pull(context.Background(), Spec{URL: srv.URL + "/404"}, c.w); !errors.Is(err, ErrHTTPStatus) {
		t.Fatal(err)
	}
	if err := Pull(context.Background(), Spec{URL: srv.URL + "/a"}, c.w); !errors.Is(err, ErrRedirect) {
		t.Fatal("不跟随时应报重定向错误", err)
	}
	if err := Pull(context.Background(), Spec{URL: srv.URL + "/loop", Follow: true, MaxRedirects: 3}, c.w); !errors.Is(err, ErrRedirect) {
		t.Fatal("超过上限", err)
	}
	cache := &RedirectCache{}
	s := Spec{URL: srv.URL + "/a", Follow: true, Remember: true, Redirects: cache}
	if err := Pull(context.Background(), s, c.w); !errors.Is(err, ErrNoData) || c.String() != "data" {
		t.Fatal(err, c.String())
	}
	if cache.Get(srv.URL+"/a") != srv.URL+"/b" {
		t.Fatal("没有记住跳转后的地址")
	}
	before := hitsA.Load()
	Pull(context.Background(), s, c.w)
	if hitsA.Load() != before {
		t.Fatal("记住地址后仍访问原地址", hitsA.Load())
	}
}

func TestHLSInput(t *testing.T) {
	var mu sync.Mutex
	seq := 10
	mux := http.NewServeMux()
	mux.HandleFunc("/master.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nlow/index.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=3000000\nhigh/index.m3u8\n")
	})
	mux.HandleFunc("/high/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		s := seq
		seq++ // 每次刷新多一个分片
		mu.Unlock()
		fmt.Fprintf(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:%d\n", s)
		for i := 0; i < 5; i++ {
			fmt.Fprintf(w, "#EXTINF:1.0,\nseg%d.ts\n", s+i)
		}
	})
	mux.HandleFunc("/high/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "[%s]", strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/high/seg"), ".ts"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var c collect
	ctx, cancel := context.WithTimeout(context.Background(), 1800*time.Millisecond)
	defer cancel()
	Pull(ctx, Spec{URL: srv.URL + "/master.m3u8"}, c.w)
	// 从倒数第 3 个分片开始，之后按序号连续、不重复
	got := c.String()
	if !strings.HasPrefix(got, "[12][13][14][15]") {
		t.Fatal(got)
	}
	for i := 12; i < 16; i++ {
		if strings.Count(got, fmt.Sprintf("[%d]", i)) != 1 {
			t.Fatal("分片重复或缺失", got)
		}
	}
}

// 运营商回看（FromStart）：列表里的分片从第一个开始全部送出，播到结尾（ENDLIST）把排着的都送完再结束
func TestHLSFromStart(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("playseek") == "" {
			http.Error(w, "no playseek", 404)
			return
		}
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:100\n")
		for i := 0; i < 6; i++ {
			fmt.Fprintf(w, "#EXTINF:0.05,\nseg%d.ts\n", 100+i)
		}
		fmt.Fprint(w, "#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "[%s]", strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/seg"), ".ts"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	var c collect
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := Pull(ctx, Spec{URL: srv.URL + "/index.m3u8?playseek=20261209200000-20261209210000", FromStart: true}, c.w)
	if !errors.Is(err, ErrHLSEnded) || c.String() != "[100][101][102][103][104][105]" {
		t.Fatalf("回看应从头送到尾：%v %s", err, c.String())
	}
}

func TestHLSErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/stall.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:1\n#EXTINF:1,\na.ts\n")
	})
	mux.HandleFunc("/a.ts", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("x")) })
	mux.HandleFunc("/end.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\na.ts\n#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/enc.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n#EXTINF:1,\na.ts\n")
	})
	mux.HandleFunc("/bad.m3u8", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>") })
	mux.HandleFunc("/broken.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\nx1.ts\n#EXTINF:1,\nx2.ts\n#EXTINF:1,\nx3.ts\n")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cases := map[string]error{"/stall.m3u8": ErrHLSStalled, "/end.m3u8": ErrHLSEnded, "/enc.m3u8": ErrHLSEncrypt,
		"/bad.m3u8": ErrBadPlaylist, "/broken.m3u8": ErrHLSSegments}
	for path, want := range cases {
		err := Pull(context.Background(), Spec{URL: srv.URL + path, Timeout: 200 * time.Millisecond}, func([]byte) {})
		if !errors.Is(err, want) {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestUDPUnicast(t *testing.T) {
	// 找一个空闲端口
	l, _ := net.ListenPacket("udp4", "127.0.0.1:0")
	port := l.LocalAddr().(*net.UDPAddr).Port
	l.Close()
	var c collect
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() {
		done <- Pull(ctx, Spec{URL: fmt.Sprintf("udp://127.0.0.1:%d", port), Timeout: 300 * time.Millisecond}, c.w)
	}()
	time.Sleep(100 * time.Millisecond)
	conn, _ := net.Dial("udp4", fmt.Sprintf("127.0.0.1:%d", port))
	conn.Write([]byte("hello"))
	conn.Close()
	err := <-done
	cancel()
	if !errors.Is(err, ErrNoData) || c.String() != "hello" {
		t.Fatal(err, c.String())
	}
	if err := Pull(context.Background(), Spec{URL: "udp://239.1.1.1:5000", Device: "nosuchdev0"}, c.w); !errors.Is(err, ErrNoDevice) {
		t.Fatal(err)
	}
}

// 上游重启、分片序号从头开始：马上报 ErrHLSReset 让频道重连，不要等到判断断流（约 30 秒）。
func TestHLSSequenceReset(t *testing.T) {
	var mu sync.Mutex
	seq, calls := 1000, 0
	mux := http.NewServeMux()
	mux.HandleFunc("/index.m3u8", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		if calls == 3 {
			seq = 0 // 上游重启
		}
		s := seq
		seq++
		mu.Unlock()
		fmt.Fprintf(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:%d\n", s)
		for i := 0; i < 5; i++ {
			fmt.Fprintf(w, "#EXTINF:1.0,\nseg%d.ts\n", s+i)
		}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "x") })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	var c collect
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	err := Pull(ctx, Spec{URL: srv.URL + "/index.m3u8"}, c.w)
	if !errors.Is(err, ErrHLSReset) {
		t.Fatal("应报上游序号重新开始", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatal("应很快发现", d)
	}
}
