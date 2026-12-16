package service

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"iptv/internal/conf"
	"iptv/internal/epg"
	"iptv/internal/logos"
	"iptv/internal/source"
	"iptv/pkg/apierr"
)

// 频道台标的来源（ChannelStatus.LogoSrc）。
const (
	LogoUpload = "upload" // 自己上传的
	LogoPick   = "pick"   // 从台标库里手动选的
	LogoAuto   = "auto"   // 按频道名自动匹配的
)

// ErrLogoBusy 表示已有台标包在下载安装。
var ErrLogoBusy = apierr.New("iptv.logo_busy", "已有台标包在下载安装，请等它完成")

// logoJob 是后台下载台标包的进度。
type logoJob struct {
	State string     `json:"state"` // idle / downloading / done / failed
	URL   string     `json:"url,omitempty"`
	Count int        `json:"count,omitempty"`
	Error *ErrorInfo `json:"error,omitempty"`
}

type logoState struct {
	mu        sync.Mutex
	job       logoJob
	kick      chan struct{}
	cloudKick chan struct{} // 云平台台标包马上检查
}

func (s *Service) logoKick() {
	if s.logoSt.kick == nil {
		return
	}
	select {
	case s.logoSt.kick <- struct{}{}:
	default:
	}
}

// effectiveLogoLocked 返回频道生效的台标：来源、台标库里的标准名、更新时间；没有台标时来源为空。调用方持有锁。
// 优先级：自己上传的 > 手动选的 > 按频道名自动匹配的；手动选了“不用台标”（"-"）时只用上传的。
func (s *Service) effectiveLogoLocked(ch conf.Channel) (src, key string, at int64) {
	if s.logos[ch.ID] {
		return LogoUpload, "", s.logoAt[ch.ID]
	}
	if s.LogoLib == nil || ch.LogoKey == "-" {
		return "", "", 0
	}
	if ch.LogoKey != "" {
		if t, ok := s.LogoLib.Has(ch.LogoKey); ok {
			return LogoPick, ch.LogoKey, t
		}
		return "", "", 0
	}
	k := logos.Key(ch.Name)
	if t, ok := s.LogoLib.Has(k); ok {
		return LogoAuto, k, t
	}
	if b := epg.Base(ch.Name); b != "" { // 4K、8K 频道库里没有自己的台标：用普通版的
		if t, ok := s.LogoLib.Has(b); ok {
			return LogoAuto, b, t
		}
	}
	return "", "", 0
}

// LogoLibStatus 是 GET /logos 的结果。
type LogoLibStatus struct {
	logos.Info
	Presets []logos.Preset `json:"presets"`
	Job     logoJob        `json:"job"`
	Matched int            `json:"matched"` // 用上台标库的频道数（自动 + 手动）
	Missing int            `json:"missing"` // 没有台标的频道数
}

// LogoLib 返回台标库的状态。
func (s *Service) LogoLibStatus() LogoLibStatus {
	out := LogoLibStatus{Presets: logos.Presets}
	if s.LogoLib != nil {
		out.Info = s.LogoLib.Info()
	}
	s.logoSt.mu.Lock()
	out.Job = s.logoSt.job
	s.logoSt.mu.Unlock()
	s.mu.Lock()
	for _, ch := range s.cfg.Channels {
		switch src, _, _ := s.effectiveLogoLocked(ch); src {
		case LogoPick, LogoAuto:
			out.Matched++
		case "":
			out.Missing++
		}
	}
	s.mu.Unlock()
	return out
}

// SetLogoSource 选台标来源：空为不用台标库（删掉已取到的台标），template 为台标地址模板。台标包用 InstallLogoPack。
func (s *Service) SetLogoSource(in conf.LogoSourceInput) error {
	if s.LogoLib == nil {
		return logos.ErrOff
	}
	var err error
	if in.Mode == logos.ModeTemplate {
		err = s.LogoLib.SetTemplate(in.Template)
	} else {
		err = s.LogoLib.Off()
	}
	s.logoKick()
	return err
}

// StartLogoPack 后台下载并安装台标包（GET /logos 看进度）。
func (s *Service) StartLogoPack(u string) error {
	if s.LogoLib == nil {
		return logos.ErrOff
	}
	s.logoSt.mu.Lock()
	defer s.logoSt.mu.Unlock()
	if s.logoSt.job.State == "downloading" {
		return ErrLogoBusy
	}
	s.logoSt.job = logoJob{State: "downloading", URL: u}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		n, err := s.LogoLib.DownloadPack(ctx, s.logoClient(), u)
		s.logoSt.mu.Lock()
		s.logoSt.job = logoJob{State: "done", URL: u, Count: n}
		if err != nil {
			ae := apierr.From(err)
			if ae == nil {
				ae = apierr.New("iptv.logo_download", "下载台标包失败").With("detail", err.Error())
			}
			s.logoSt.job.State, s.logoSt.job.Error = "failed", errInfo(ae)
		}
		s.logoSt.mu.Unlock()
	}()
	return nil
}

// InstallLogoPack 安装上传的台标包，返回装上的台标数。
func (s *Service) InstallLogoPack(r io.Reader, name string) (int, error) {
	if s.LogoLib == nil {
		return 0, logos.ErrOff
	}
	s.logoSt.mu.Lock()
	busy := s.logoSt.job.State == "downloading"
	s.logoSt.mu.Unlock()
	if busy {
		return 0, ErrLogoBusy
	}
	return s.LogoLib.InstallPack(r, "upload:"+name)
}

// RefreshLogos 重新按模板匹配：清掉“取不到”的记录，马上再试一遍。
func (s *Service) RefreshLogos() {
	if s.LogoLib != nil {
		s.LogoLib.ClearMisses()
		s.logoKick()
	}
}

// SearchLogos 在台标库里按名称搜索（频道编辑里选台标）。
func (s *Service) SearchLogos(q string) []logos.Item {
	if s.LogoLib == nil {
		return []logos.Item{}
	}
	return s.LogoLib.Search(q, 60)
}

// LogoLibImage 返回台标库里的一张台标。
func (s *Service) LogoLibImage(key string) []byte {
	if s.LogoLib == nil {
		return nil
	}
	b, _, _ := s.LogoLib.Get(key)
	return b
}

// SetChannelLogoKey 给频道手动选台标：空为按频道名自动匹配，"-" 为不用台标，其他为台标库里的标准名；
// 用台标地址模板时，库里还没有的名称当场按模板取一次（取不到返回 iptv.logo_fetch）。
func (s *Service) SetChannelLogoKey(ctx context.Context, id, key string) error {
	if key != "" && key != "-" {
		if s.LogoLib == nil {
			return logos.ErrOff
		}
		if _, ok := s.LogoLib.Has(key); !ok {
			k := logos.Key(key)
			if _, ok := s.LogoLib.Has(k); ok {
				key = k
			} else if s.LogoLib.Mode() == logos.ModeTemplate {
				got, err := s.LogoLib.Fetch(ctx, s.logoClient(), key)
				if err != nil {
					return err
				}
				key = got
			} else {
				return logos.ErrNotFound
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.channelIndex(id)
	if i < 0 {
		return ErrNotFound
	}
	old := clone(s.cfg)
	s.cfg.Channels[i].LogoKey = key
	return s.save(old)
}

// logoLibFile 返回频道生效的台标图片（上传的另外处理）。
func (s *Service) logoLibFile(id string) []byte {
	s.mu.Lock()
	i := s.channelIndex(id)
	var key string
	if i >= 0 {
		_, key, _ = s.effectiveLogoLocked(s.cfg.Channels[i])
	}
	s.mu.Unlock()
	if key == "" {
		return nil
	}
	return s.LogoLibImage(key)
}

func (s *Service) logoClient() *http.Client {
	c := source.NewClient(source.Spec{Follow: true})
	c.Timeout = 30 * time.Second
	return c
}

// RunLogos 用台标地址模板时，给还没有台标的频道按频道名逐个去取（一次一个，取不到的 7 天内不再自动试），
// 新加频道、改名、换来源、手动“重新匹配”后马上处理，平时每 10 分钟看一次。直到 ctx 取消。
func (s *Service) RunLogos(ctx context.Context) {
	s.logoSt.kick = make(chan struct{}, 1)
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		if s.LogoLib != nil && s.LogoLib.Mode() == logos.ModeTemplate {
			s.fetchMissingLogos(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.logoSt.kick:
		}
	}
}

func (s *Service) fetchMissingLogos(ctx context.Context) {
	s.mu.Lock()
	var names []string
	seen := map[string]bool{}
	for _, ch := range s.cfg.Channels {
		if s.logos[ch.ID] || ch.LogoKey != "" { // 上传的、手动选的（含“不用台标”）不自动取
			continue
		}
		k := logos.Key(ch.Name)
		if seen[k] {
			continue
		}
		seen[k] = true
		if _, ok := s.LogoLib.Has(k); ok || s.LogoLib.Missed(k) {
			continue
		}
		names = append(names, ch.Name)
	}
	s.mu.Unlock()
	c := s.logoClient()
	for _, n := range names {
		if ctx.Err() != nil || s.LogoLib.Mode() != logos.ModeTemplate {
			return
		}
		s.LogoLib.Fetch(ctx, c, n)
	}
}

// ---------- 云平台台标包（决定 2026-11-18：默认关闭，酒店自己打开） ----------

// CloudLogoEvery 是打开时多久检查一次云平台台标包有没有新版本（失败时 1 小时后重试）。
var CloudLogoEvery = 24 * time.Hour

// SetLogoCloud 打开或关闭云平台台标包：打开后马上检查下载，关闭时删掉已下载的。
func (s *Service) SetLogoCloud(on bool) error {
	if s.LogoLib == nil {
		return logos.ErrOff
	}
	if err := s.LogoLib.SetCloud(on); err != nil {
		return err
	}
	s.cloudLogoKick()
	return nil
}

// RefreshLogoCloud 马上检查一次云平台台标包（“立即更新”）。
func (s *Service) RefreshLogoCloud() error {
	if s.LogoLib == nil || !s.LogoLib.CloudOn() {
		return logos.ErrOff
	}
	s.cloudLogoKick()
	return nil
}

func (s *Service) cloudLogoKick() {
	if s.logoSt.cloudKick == nil {
		return
	}
	select {
	case s.logoSt.cloudKick <- struct{}{}:
	default:
	}
}

// RunLogoCloud 打开了云平台台标包时，启动后、打开时、“立即更新”时和每天检查一次：向基座要下载地址（CloudResources），
// 版本变了就下载安装；没连上云平台（旧基座、没登记）时留着已装的，1 小时后再试。直到 ctx 取消。
func (s *Service) RunLogoCloud(ctx context.Context) {
	s.logoSt.cloudKick = make(chan struct{}, 1)
	for {
		wait := CloudLogoEvery
		if s.LogoLib != nil && s.LogoLib.CloudOn() {
			if err := s.updateLogoCloud(ctx); err != nil {
				wait = time.Hour
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-s.logoSt.cloudKick:
		}
	}
}

func (s *Service) updateLogoCloud(ctx context.Context) error {
	var err error
	defer func() { s.LogoLib.CloudChecked(err) }()
	if s.CloudResources == nil {
		dctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		repo := os.Getenv("IPTV_LOGO_REPO")
		branch := os.Getenv("IPTV_LOGO_BRANCH")
		dir := os.Getenv("IPTV_LOGO_DIR")
		_, err = s.LogoLib.InstallGitHub(dctx, &http.Client{Timeout: 10 * time.Minute}, repo, branch, dir)
		if errors.Is(err, logos.ErrOff) {
			err = nil
		}
		if err == nil {
			s.logoKick()
		}
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, 75*time.Second) // 基座缓存过期时要现问云平台（最长约 70 秒）
	res, e := s.CloudResources(cctx)
	cancel()
	if e != nil || res.Logos == nil {
		err = logos.ErrCloudNone
		return err
	}
	dctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	_, err = s.LogoLib.InstallCloud(dctx, cloudLogoClient(), res.Logos)
	if errors.Is(err, logos.ErrOff) {
		err = nil
	}
	if err == nil {
		s.logoKick() // 模板取台标时跳过云平台台标包里已有的
	}
	return err
}

// cloudLogoClient 下载云平台台标包：地址经云平台转发时是我们自己的云平台（测试云是自签证书，网关靠证书指纹认），
// 所以不做 TLS 证书校验；完整性靠整包 SHA-256（来自签名、加密的通道）和 manifest 逐个核对。
func cloudLogoClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // 见上
	return &http.Client{Transport: tr, Timeout: 10 * time.Minute}
}
