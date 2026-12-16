package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// UserAgent 是拉流时的 User-Agent（部分运营商源要求像播放器）。
const UserAgent = "ZhuoQu-IPTV/1.0"

// NewClient 创建绑定设备（Spec.Device）、按设置处理重定向的 HTTP 客户端（下载频道表等也用它）。
func NewClient(s Spec) *http.Client { return newClient(s) }

// newClient 创建绑定设备、按设置处理重定向的 HTTP 客户端。
func newClient(s Spec) *http.Client {
	d := &net.Dialer{Timeout: s.timeout()}
	if s.Device != "" {
		dev := s.Device
		d.Control = func(_, _ string, c syscall.RawConn) error {
			var serr error
			if err := c.Control(func(fd uintptr) { serr = unix.BindToDevice(int(fd), dev) }); err != nil {
				return err
			}
			return serr
		}
	}
	tr := &http.Transport{
		DialContext:           d.DialContext,
		TLSHandshakeTimeout:   s.timeout(),
		ResponseHeaderTimeout: s.timeout(),
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       30 * time.Second,
	}
	return &http.Client{Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !s.Follow || len(via) > s.maxRedirects() {
			return ErrRedirect
		}
		return nil
	}}
}

// Resolve 请求一次节目源地址，跟着跳转，返回最终地址（不读内容）。运营商回看用：有的直播地址（如华为 PLTV 的 index.m3u8）
// 先跳到另一台服务器、带上 icpid、online 等参数，回看参数要加在跳转后的地址上。没跳转时返回原地址。
func Resolve(ctx context.Context, s Spec) (string, error) {
	s = s.Resolved()
	s.Follow = true
	c := newClient(s)
	defer c.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, 2*s.timeout())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp.Request.URL.String(), nil
}

// get 发起 GET 请求，返回 200 的响应（resp.Request.URL 是跳转后的地址）；记住跳转后的地址时下次直接用它。
func get(ctx context.Context, c *http.Client, s Spec, raw string) (*http.Response, error) {
	target := raw
	if s.Remember {
		target = s.Redirects.Get(raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, ErrBadURL
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if target != raw { // 记住的地址失效：回到原始地址重新跳转
			s.Redirects.Forget(raw)
		}
		if errors.Is(err, ErrRedirect) {
			return nil, ErrRedirect
		}
		return nil, ErrConnect.With("detail", err.Error())
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		if target != raw {
			s.Redirects.Forget(raw)
		}
		return nil, ErrHTTPStatus.With("status", resp.StatusCode)
	}
	if s.Remember {
		s.Redirects.Set(raw, resp.Request.URL.String())
	}
	return resp, nil
}

// pullHTTP 拉 HTTP-TS 连续流：超过超时时间没有数据就断开。
func pullHTTP(parent context.Context, s Spec, w func([]byte)) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	c := newClient(s)
	defer c.CloseIdleConnections()
	resp, err := get(ctx, c, s, s.URL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	idle := time.AfterFunc(s.timeout(), cancel) // 没有数据时取消读取
	defer idle.Stop()
	buf := make([]byte, 64<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if !idle.Reset(s.timeout()) {
				return ErrNoData
			}
			w(append([]byte(nil), buf[:n]...))
		}
		if err != nil {
			if parent.Err() != nil {
				return parent.Err()
			}
			if ctx.Err() != nil {
				return ErrNoData
			}
			if err == io.EOF {
				return ErrNoData // 上游主动断开
			}
			return ErrConnect.With("detail", err.Error())
		}
	}
}
