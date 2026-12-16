package channel

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"iptv/internal/hub"
	"iptv/internal/source"
	"iptv/internal/ts/tsgen"
)

// flakyServer 是可以下线、再在同一端口上线的节目源（HTTP-TS 和 m3u8）。
type flakyServer struct {
	addr string
	mu   sync.Mutex
	ln   net.Listener
	srv  *http.Server
	seq  int
}

func newFlaky(t *testing.T) *flakyServer {
	f := &flakyServer{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.addr = ln.Addr().String()
	f.serve(ln)
	return f
}

func (f *flakyServer) serve(ln net.Listener) {
	mux := http.NewServeMux()
	g := &tsgen.Gen{GOP: 10}
	var gmu sync.Mutex
	frames := func(n int) []byte { gmu.Lock(); defer gmu.Unlock(); return g.Frames(n) }
	mux.HandleFunc("/live.ts", func(w http.ResponseWriter, r *http.Request) {
		for {
			if _, err := w.Write(frames(5)); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	})
	mux.HandleFunc("/live.m3u8", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.seq++
		s := f.seq
		f.mu.Unlock()
		fmt.Fprintf(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:%d\n#EXTINF:1,\nseg%d.ts\n#EXTINF:1,\nseg%d.ts\n", s, s, s+1)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { w.Write(frames(25)) })
	srv := &http.Server{Handler: mux}
	f.mu.Lock()
	f.ln, f.srv = ln, srv
	f.mu.Unlock()
	go srv.Serve(ln)
}

// down 下线：关闭监听和全部连接（连接被拒绝）。
func (f *flakyServer) down() {
	f.mu.Lock()
	srv := f.srv
	f.mu.Unlock()
	srv.Close()
}

// up 在原端口重新上线。
func (f *flakyServer) up(t *testing.T) {
	var ln net.Listener
	var err error
	for i := 0; i < 50; i++ {
		if ln, err = net.Listen("tcp", f.addr); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	f.serve(ln)
}

// 真实拉流：源下线后频道进入重连，源恢复后自己接上（HTTP-TS 和 m3u8 两种）
func TestRecoverAfterSourceOffline(t *testing.T) {
	for _, path := range []string{"/live.ts", "/live.m3u8"} {
		t.Run(path, func(t *testing.T) {
			f := newFlaky(t)
			defer f.down()
			pol := Policy{BackoffMin: 50 * time.Millisecond, BackoffMax: 300 * time.Millisecond, SwitchFails: 3,
				SwitchAfter: time.Second, ProbeEvery: time.Hour, StableFor: time.Second, GiveUp: time.Hour}
			r := &Runner{Loop: true, Hub: hub.New(false, nil), Policy: pol,
				Specs: []source.Spec{{URL: "http://" + f.addr + path, Timeout: 500 * time.Millisecond}}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go r.Run(ctx)
			waitFor(t, "开始运行", func() bool { return r.Status().State == StateRunning })

			f.down()
			waitFor(t, "源下线后进入重连", func() bool { return r.Status().State == StateReconnecting })
			time.Sleep(time.Second) // 离线一段时间，期间不断重试
			n := r.Status().Reconnects
			if n < 2 {
				t.Fatal("离线期间应不断重试", n)
			}
			f.up(t)
			waitFor(t, "源恢复后自己接上", func() bool { return r.Status().State == StateRunning })
		})
	}
}
