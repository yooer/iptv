package service

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"iptv/pkg/modkit"
)

// VIPAddr 是 IPTV 的固定地址：内网和 VLAN 发往 VIPAddr:80 的连接由路由系统在内核里转到 IPTV 输出端口。
// 播放器和第三方播放器只认 http://198.19.255.254/…，端口改了、中间多一层路由器、盒子 DNS 写死运营商的都能用。
// 地址在 198.18.0.0/15（测试保留段）末尾，避开 Clash fake-ip 默认用的 198.18.0.0/16。
const VIPAddr = "198.19.255.254"

// VIPName 是固定地址的内网域名前缀：路由系统在本机 DNS 里加 iptv.internal → VIPAddr（路由系统 0.2.19 起；盒子 DNS 不用网关时解析不了，
// 所以页面主推固定地址，域名作为“也可以用”）。
const VIPName = "iptv"

// VIPRule 是 PUT router:/local/vip 的一条规则（SDK 的 modkit.VIPRule；IPTV 总是填 open: true：路由系统 0.2.21 以前靠它放行未认证设备；0.2.21 起不再看 open，固定地址默认放行，由认证计费按模块关）。
type VIPRule = modkit.VIPRule

// VIPStatus 是固定地址的状态（页面显示）。
type VIPStatus struct {
	Addr   string `json:"addr"`
	ToPort int    `json:"to_port"`
	On     bool   `json:"on"`               // 服务设置“自动发现”开着
	Domain string `json:"domain,omitempty"` // 生效时的内网域名（iptv.internal）
	State  string `json:"state"`            // ok 已生效 / off 已关闭（已撤销）/ pending 还没设上 / unsupported 路由系统太旧 / conflict 被别的模块占用 / error
	Module string `json:"module,omitempty"` // state 为 conflict 时：占用这个地址或域名的模块
	Error  string `json:"error,omitempty"`  // state 为 error 时
	At     int64  `json:"at,omitempty"`     // 最近一次成功设置的时间
}

type vipState struct {
	mu      sync.Mutex
	status  VIPStatus
	applied VIPRule // 最近一次设置成功的规则（零值：已撤销）
	kick    chan struct{}
}

func (s *Service) vipKick() {
	if s.vip.kick == nil {
		return
	}
	select {
	case s.vip.kick <- struct{}{}:
	default:
	}
}

// wantVIP 返回按当前设置应有的规则；关了“自动发现”时返回零值（撤销）。
func (s *Service) wantVIP() VIPRule {
	s.mu.Lock()
	set := s.cfg.Settings
	s.mu.Unlock()
	if !set.DiscoverOn() {
		return VIPRule{}
	}
	return VIPRule{Addr: VIPAddr, Port: 80, ToPort: set.Port, Proto: "tcp", Open: true, Name: VIPName}
}

// VIP 返回固定地址的状态。
func (s *Service) VIP() VIPStatus {
	want := s.wantVIP()
	s.mu.Lock()
	port := s.cfg.Settings.Port
	s.mu.Unlock()
	s.vip.mu.Lock()
	defer s.vip.mu.Unlock()
	st := s.vip.status
	st.Addr, st.ToPort, st.On = VIPAddr, port, want != (VIPRule{})
	switch {
	case st.State == "" || (st.State == "ok" && s.vip.applied != want):
		st.State = "pending"
	case st.State == "ok" && !st.On:
		st.State = "off"
	}
	if st.State == "ok" {
		st.Domain = VIPName + "." + modkit.VIPDomain
	}
	return st
}

// RunVIP 把固定地址的规则同步给路由系统：启动时、改输出端口或“自动发现”开关时马上设（关闭时发空规则撤销），
// 失败（路由系统没运行）每 10 秒重试，平时每 5 分钟重设一次（路由系统重启后恢复）。直到 ctx 取消；SetVIP 为空时不做。
func (s *Service) RunVIP(ctx context.Context) {
	if s.SetVIP == nil {
		return
	}
	s.vip.kick = make(chan struct{}, 1)
	for {
		want := s.wantVIP()
		var rules []VIPRule
		if want != (VIPRule{}) {
			rules = []VIPRule{want}
		}
		err := s.SetVIP(ctx, rules)
		s.vip.mu.Lock()
		switch {
		case err == nil:
			s.vip.status = VIPStatus{State: "ok", At: s.Now().Unix()}
			s.vip.applied = want
		case isNotFound(err):
			s.vip.status = VIPStatus{State: "unsupported"}
		case errors.Is(err, modkit.ErrVIPConflict):
			s.vip.status = VIPStatus{State: "conflict", Module: conflictModule(err)}
		default:
			s.vip.status = VIPStatus{State: "error", Error: err.Error()}
		}
		s.vip.mu.Unlock()
		wait := 5 * time.Minute
		if err != nil {
			wait = 10 * time.Second
			if isNotFound(err) || errors.Is(err, modkit.ErrVIPConflict) {
				wait = 5 * time.Minute // 路由系统太旧、被别的模块占用：一时好不了，5 分钟再试
			}
		}
		select {
		case <-ctx.Done():
			if s.vip.applied != (VIPRule{}) { // 退出时撤销（路由系统也会在模块停止后 20 秒内撤销）
				cctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				s.SetVIP(cctx, nil)
				cancel()
			}
			return
		case <-time.After(wait):
		case <-s.vip.kick:
		}
	}
}

// conflictModule 取 router.vip_conflict 里占用的模块名（params.module）。
func conflictModule(err error) string {
	var re *modkit.RemoteError
	if errors.As(err, &re) {
		if m, ok := re.Params["module"].(string); ok {
			return m
		}
	}
	return ""
}

// isNotFound 判断本机接口返回 404（路由系统太旧，没有这个接口）。
func isNotFound(err error) bool {
	var re *modkit.RemoteError
	return errors.As(err, &re) && re.Status == http.StatusNotFound
}
