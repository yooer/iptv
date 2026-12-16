package logos

import (
	"context"
	"crypto/tls"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

var cfPrefixes = []string{
	"104.16.132.", "104.17.148.", "104.18.25.", "104.19.120.", "104.20.88.",
	"104.21.45.", "104.22.10.", "104.24.12.", "104.25.60.", "104.26.8.",
	"172.64.80.", "172.65.12.", "172.66.40.", "172.67.150.",
	"162.159.128.", "162.159.135.",
	"188.114.96.", "188.114.97.",
	"141.101.90.", "108.162.198.",
}

// CFStatus 表示当前 Cloudflare 优选节点状态。
type CFStatus struct {
	Host      string `json:"host"`
	IP        string `json:"ip,omitempty"`
	RTT       int64  `json:"rtt_ms,omitempty"`
	UpdatedAt int64  `json:"updated_at,omitempty"`
}

var cfCache struct {
	mu        sync.Mutex
	ip        string
	rtt       int64
	updatedAt int64
	exp       time.Time
}

// GetCFStatus 返回当前缓存的 Cloudflare 优选 IP 状态。
func GetCFStatus() CFStatus {
	cfCache.mu.Lock()
	defer cfCache.mu.Unlock()
	return CFStatus{
		Host:      "gh.tool.do",
		IP:        cfCache.ip,
		RTT:       cfCache.rtt,
		UpdatedAt: cfCache.updatedAt,
	}
}

// PickCFIP 并发探测 Cloudflare 常用 IP 段，返回访问目标域名延迟最低的可用 IP。
func PickCFIP(ctx context.Context, host string) string {
	return pickCFIP(ctx, host, false)
}

// RefreshCFIP 强制重新测速并更新缓存中的最优 Cloudflare IP。
func RefreshCFIP(ctx context.Context, host string) string {
	return pickCFIP(ctx, host, true)
}

// RunCFPicker 在后台定时（每 30 分钟）自动测速并更新最优 Cloudflare IP。
func RunCFPicker(ctx context.Context) {
	RefreshCFIP(ctx, "gh.tool.do")
	tk := time.NewTicker(30 * time.Minute)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			RefreshCFIP(ctx, "gh.tool.do")
		}
	}
}

func pickCFIP(ctx context.Context, host string, force bool) string {
	if !force {
		cfCache.mu.Lock()
		if cfCache.ip != "" && time.Now().Before(cfCache.exp) {
			ip := cfCache.ip
			cfCache.mu.Unlock()
			return ip
		}
		cfCache.mu.Unlock()
	}

	type res struct {
		ip  string
		dur time.Duration
	}
	ch := make(chan res, len(cfPrefixes))
	var wg sync.WaitGroup
	for _, pfx := range cfPrefixes {
		ip := pfx + strconv.Itoa(rand.IntN(200)+2)
		wg.Add(1)
		go func(cand string) {
			defer wg.Done()
			pctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			defer cancel()
			start := time.Now()
			tr := &http.Transport{
				DialContext: func(c context.Context, network, addr string) (net.Conn, error) {
					_, port, _ := net.SplitHostPort(addr)
					if port == "" {
						port = "443"
					}
					return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(c, "tcp", net.JoinHostPort(cand, port))
				},
				TLSClientConfig: &tls.Config{ServerName: host},
			}
			defer tr.CloseIdleConnections()
			cli := &http.Client{Transport: tr, Timeout: 2500 * time.Millisecond}
			req, err := http.NewRequestWithContext(pctx, http.MethodHead, "https://"+host+"/", nil)
			if err != nil {
				return
			}
			resp, err := cli.Do(req)
			if err != nil {
				return
			}
			resp.Body.Close()
			if resp.StatusCode > 0 && resp.StatusCode < 500 {
				ch <- res{ip: cand, dur: time.Since(start)}
			}
		}(ip)
	}
	go func() {
		wg.Wait()
		close(ch)
	}()

	var best res
	for r := range ch {
		if best.ip == "" || r.dur < best.dur {
			best = r
		}
	}
	if best.ip != "" {
		rtt := best.dur.Milliseconds()
		slog.Info("台标下载已选定最优 CF IP", "host", host, "ip", best.ip, "rtt_ms", rtt)
		cfCache.mu.Lock()
		cfCache.ip = best.ip
		cfCache.rtt = rtt
		cfCache.updatedAt = time.Now().Unix()
		cfCache.exp = time.Now().Add(30 * time.Minute)
		cfCache.mu.Unlock()
	}
	return best.ip
}

// CFClient 返回将 gh.tool.do / raw.gh.tool.do 定向到最优 Cloudflare IP 的 HTTP 客户端。
func CFClient(ctx context.Context, timeout time.Duration) *http.Client {
	cfIP := PickCFIP(ctx, "gh.tool.do")
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if cfIP != "" {
		dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		tr.DialContext = func(c context.Context, network, addr string) (net.Conn, error) {
			h, port, err := net.SplitHostPort(addr)
			if err == nil && (h == "gh.tool.do" || h == "raw.gh.tool.do") {
				return dialer.DialContext(c, network, net.JoinHostPort(cfIP, port))
			}
			return dialer.DialContext(c, network, addr)
		}
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}
