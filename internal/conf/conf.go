// Package conf 是 IPTV 模块的配置：服务设置、频道、组播上联，保存在 /etc/zq_iptv/config.json。
//
// 每个请求体类型（ChannelInput、UplinkInput、Settings）实现 Validate：只查格式、范围、必填并规范化，
// 不读配置。依赖当前配置的检查（重名、上联是否存在）在 service 包的业务方法里做。
package conf

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"iptv/internal/logos"
	"iptv/internal/video"
)

// DefaultPath 是默认 SQLite 数据库路径。
const DefaultPath = "/home/ZhuoQu/IPTV/data/iptv.db"

// Config 是全部配置。
type Config struct {
	Settings Settings  `json:"settings"`
	Channels []Channel `json:"channels"`
	Groups   []string  `json:"groups"` // 频道分组（有顺序）；频道用到的分组都在这里
	Uplinks  []Uplink  `json:"uplinks"`
	EPG      EPG       `json:"epg"`
	// UplinkMode 是组播上联接口上次由谁建：UplinkModeRouter 为交给路由系统（模块专用接口，IPTV 0.7.0 起），空为 IPTV 自己建。
	// IPTV 1.4.0 起只交给路由系统、不再看这个字段，但交给成功后照样写：回退到 0.7.0–1.3.x 时，旧版据此启动时不先自己建
	// （免得和路由系统建的同名设备抢）。
	UplinkMode string `json:"uplink_mode,omitempty"`
}

// UplinkModeRouter 表示组播上联接口交给路由系统建（Config.UplinkMode）。
const UplinkModeRouter = "router"

// Default 返回出厂配置。
func Default() *Config {
	c := &Config{Settings: DefaultSettings(), Channels: []Channel{}, Groups: []string{}, Uplinks: []Uplink{}, EPG: EPG{Sources: []EPGSource{}}}
	c.EPG.Settings.fill()
	return c
}

// Store 读写配置文件。
type Store struct{ Path string }

// Load 读取配置；文件不存在时返回出厂配置。
func (s Store) Load() (*Config, error) {
	if isSQLitePath(s.Path) {
		return loadSQLite(s.Path)
	}
	b, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return nil, err
	}
	c := Default()
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	normalizeConfig(c)
	return c, nil
}

func normalizeConfig(c *Config) {
	c.Settings.fill()
	if c.Channels == nil {
		c.Channels = []Channel{}
	}
	if c.Uplinks == nil {
		c.Uplinks = []Uplink{}
	}
	if c.EPG.Sources == nil {
		c.EPG.Sources = []EPGSource{}
	}
	c.EPG.Settings.fill()
	c.SyncGroups()
	c.MigrateSubs()
}

// Save 原子写入配置（SQLite 使用事务提交；JSON 使用临时文件改名）。
func (s Store) Save(c *Config) error {
	if isSQLitePath(s.Path) {
		return saveSQLite(s.Path, c)
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return err
	}
	tmp := s.Path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path)
}

var idRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// ValidID 检查路径里的对象 ID（频道 ID、上联网口名）格式。
func ValidID(id string) bool { return idRe.MatchString(id) }

// VideoNameInput 是修改视频文件名称的请求体（PUT /videos/{id}）。
type VideoNameInput struct {
	Name string `json:"name"`
}

// Validate 检查名称（规则同 video.CleanName：最多 64 字，不含逗号、#、斜杠和控制字符）。
func (in *VideoNameInput) Validate() error {
	n, err := video.CleanName(in.Name)
	if err != nil {
		return err
	}
	in.Name = n
	return nil
}

// LogoSourceInput 是选台标来源的请求体（PUT /logos/source）：mode 为空不用台标库，template 用台标地址模板。
type LogoSourceInput struct {
	Mode     string `json:"mode"`
	Template string `json:"template"`
}

// Validate 检查来源。
func (in *LogoSourceInput) Validate() error {
	in.Template = strings.TrimSpace(in.Template)
	switch in.Mode {
	case "":
		in.Template = ""
	case "template":
		return logos.CheckTemplate(in.Template)
	default:
		return ErrBadField.With("field", "mode")
	}
	return nil
}

// LogoCloudInput 是打开 / 关闭云平台台标包的请求体（PUT /logos/cloud）。
type LogoCloudInput struct {
	On bool `json:"on"`
}

// Validate 没有要检查的（开关）。
func (in *LogoCloudInput) Validate() error { return nil }

// LogoPackInput 是下载台标包的请求体（POST /logos/pack）。
type LogoPackInput struct {
	URL string `json:"url"`
}

// Validate 检查地址：只支持 http / https。
func (in *LogoPackInput) Validate() error {
	in.URL = strings.TrimSpace(in.URL)
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(in.URL) > 1024 {
		return ErrBadField.With("field", "url")
	}
	return nil
}

// LogoKeyInput 是给频道选台标的请求体（PUT /channels/{id}/logo-key）：空为自动匹配，"-" 为不用台标，其他为台标库里的名称。
type LogoKeyInput struct {
	Key string `json:"key"`
}

// Validate 检查名称长度。
func (in *LogoKeyInput) Validate() error {
	in.Key = strings.TrimSpace(in.Key)
	if len(in.Key) > 128 || strings.ContainsAny(in.Key, "\n\r/") {
		return ErrBadField.With("field", "key")
	}
	return nil
}
