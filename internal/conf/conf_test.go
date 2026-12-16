package conf

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func okChannel() ChannelInput {
	return ChannelInput{Name: " CCTV-1 综合 ", Enabled: true, Fast: true,
		Sources: []Source{{URL: "rtp://239.3.1.1:8000", Bind: "if:eth3.85"}, {URL: "http://a.com/1.m3u8", Bind: "wan:wan_2"}}}
}

func TestChannelValidate(t *testing.T) {
	in := okChannel()
	in.RestartAt = []string{"4:30", "04:30", "23:59"}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	soft := okChannel()
	soft.Fast, soft.Video, soft.Audio, soft.AVSync = false, "soft", "aac", true
	if err := soft.Validate(); err != nil || soft.Preset != "720p" {
		t.Fatal("转码默认预设", err, soft.Preset)
	}
	if in.Name != "CCTV-1 综合" || in.Run != RunAlways || in.Video != "copy" || !reflect.DeepEqual(in.RestartAt, []string{"04:30", "23:59"}) {
		t.Fatalf("规范化不对 %+v", in)
	}
	bad := []struct {
		f    func(*ChannelInput)
		want error
	}{
		{func(c *ChannelInput) { c.Name = "" }, ErrNameRequired},
		{func(c *ChannelInput) { c.Name = "a,b" }, ErrNameTooLong},
		{func(c *ChannelInput) { c.Sources = nil }, ErrSourceRequired},
		{func(c *ChannelInput) { c.Sources = make([]Source, 9) }, ErrTooManySources},
		{func(c *ChannelInput) { c.Sources[1].URL = "cctv" }, ErrBadSource},
		{func(c *ChannelInput) { c.Sources[1].Bind = "eth1" }, ErrBadBind},
		{func(c *ChannelInput) { c.Sources[0].Bind = "wan:wan" }, ErrMulticastWAN}, // 没写线路的由服务按上联自动选，见 service 的 TestMulticastAutoBind
		{func(c *ChannelInput) { c.Run = "x" }, ErrBadField},
		{func(c *ChannelInput) { c.Fast = false; c.Video = "hard" }, ErrNotYet},
		{func(c *ChannelInput) { c.Fast = false; c.Video = "soft"; c.Preset = "4k" }, ErrBadField},
		{func(c *ChannelInput) { c.Fast = false; c.AVSync = true }, ErrAVSyncAudio},
		{func(c *ChannelInput) { c.Audio = "flac" }, ErrBadField},
		{func(c *ChannelInput) { c.RestartAt = []string{"24:00"} }, ErrBadTime},
		{func(c *ChannelInput) { c.HLSSegments = 1 }, ErrOutOfRange},
		{func(c *ChannelInput) { c.No = 10000 }, ErrOutOfRange},
		{func(c *ChannelInput) { c.MaxRedirects = 11 }, ErrOutOfRange},
	}
	for i, b := range bad {
		in := okChannel()
		b.f(&in)
		if err := in.Validate(); !errors.Is(err, b.want) {
			t.Errorf("第 %d 项：%v，应为 %v", i, err, b.want)
		}
	}
}

func TestUplinkValidate(t *testing.T) {
	in := UplinkInput{Port: "eth3", Subs: []Sub{
		{VID: 85, Proto: "dhcp", Vendor: "SCITV", ClientID: "01:AA:bb", Routes: []Route{{Target: "10.10.1.7", Mask: "255.255.0.0"}}},
		{VID: 0, Proto: "static", IP: "172.16.0.2", Mask: "255.255.255.0", Gateway: "172.16.0.1", IGMP: "2"},
	}}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	if in.Subs[0].VID != 0 || in.Subs[1].ClientID != "01aabb" || in.Subs[1].Routes[0].Target != "10.10.0.0" || in.Subs[1].IGMP != "auto" {
		t.Fatalf("规范化不对 %+v", in.Subs)
	}
	if Device("eth3", 0) != "eth3" || Device("eth3", 85) != "eth3.85" {
		t.Fatal("设备名")
	}
	bad := []struct {
		f    func(*UplinkInput)
		want error
	}{
		{func(u *UplinkInput) { u.Port = "eth3.5" }, ErrBadPort},
		{func(u *UplinkInput) { u.Subs = nil }, ErrSubRequired},
		{func(u *UplinkInput) { u.Subs[0].VID = 4095 }, ErrBadVID},
		{func(u *UplinkInput) { u.Subs[0].MAC = "01:00:5e:00:00:01" }, ErrBadMAC},
		{func(u *UplinkInput) { u.Subs[0].MAC = "00:00:00:00:00:00" }, ErrBadMAC},
		{func(u *UplinkInput) { u.Subs[0].MAC = "02:11:22:33:44" }, ErrBadMAC},
		{func(u *UplinkInput) { u.Subs[0].MAC, u.Subs[1].MAC = "02:11:22:33:44:55", "02-11-22-33-44-55" }, ErrDupMAC},
		{func(u *UplinkInput) { u.Subs[0].ID, u.Subs[1].ID = 3, 3 }, ErrBadField},
		{func(u *UplinkInput) { u.Subs[1].IP = "172.16.0" }, ErrBadIP},
		{func(u *UplinkInput) { u.Subs[1].Mask = "255.0.255.0" }, ErrBadMask},
		{func(u *UplinkInput) { u.Subs[1].Gateway = "10.0.0.1" }, ErrBadGateway},
		{func(u *UplinkInput) { u.Subs[0].ClientID = "xyz" }, ErrBadDHCPOption},
		{func(u *UplinkInput) { u.Subs[0].Opt125 = "abc" }, ErrBadDHCPOption},
		{func(u *UplinkInput) { u.Subs[0].Proto = "pppoe" }, ErrBadField},
		{func(u *UplinkInput) { u.Subs[0].IGMP = "1" }, ErrBadField},
		{func(u *UplinkInput) { u.Subs[0].Routes = []Route{{Target: "1.2.3.4", Mask: "0.0.0.0"}} }, ErrBadIP},
	}
	for i, b := range bad {
		u := UplinkInput{Port: "eth3", Subs: []Sub{
			{VID: 85, Proto: "dhcp"},
			{VID: 0, Proto: "static", IP: "172.16.0.2", Mask: "255.255.255.0"},
		}}
		b.f(&u)
		if err := u.Validate(); !errors.Is(err, b.want) {
			t.Errorf("第 %d 项：%v，应为 %v", i, err, b.want)
		}
	}
}

func TestUplinkMACAndSameVID(t *testing.T) {
	// 同一 VID 可以有多个接口；MAC 统一成小写冒号；请求里的 dev 不算数
	in := UplinkInput{Port: "eth3", Subs: []Sub{
		{VID: 0, Proto: "dhcp", MAC: "02-AA-BB-CC-DD-EE", Dev: "hack"},
		{VID: 0, Proto: "dhcp"},
	}}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	if in.Subs[0].MAC != "02:aa:bb:cc:dd:ee" || in.Subs[0].Dev != "" {
		t.Fatalf("%+v", in.Subs[0])
	}
	if m := RandomMAC(); len(m) != 17 {
		t.Fatal(m)
	} else if v, ok := NormMAC(m); !ok || v != m {
		t.Fatal("随机 MAC 应是单播", m)
	}
	// 旧配置：补 ID 和设备名，设备名按原规则（频道绑定不变）；0.6.7、0.6.8 的附加接口 iptv<ID> 改名为 <网口>.<VID>.<ID>
	// （落在路由系统放行的 eth4.* 里），频道绑定跟着改；网口名太长、改名后超过 15 个字符的保留原名
	c := &Config{Uplinks: []Uplink{{ID: "eth3", UplinkInput: UplinkInput{Port: "eth3", Subs: []Sub{{VID: 0}, {VID: 85}}}},
		{ID: "eth4", UplinkInput: UplinkInput{Port: "eth4", Subs: []Sub{{ID: 7, Dev: "iptv7", VID: 0}, {ID: 6, Dev: "eth4.85", VID: 85}, {ID: 5, Dev: "iptv5", VID: 85}}}},
		{ID: "enp10s0f10", UplinkInput: UplinkInput{Port: "enp10s0f10", Subs: []Sub{{ID: 4, Dev: "iptv4", VID: 4094}}}}},
		Channels: []Channel{{Name: "A", Sources: []Source{{Bind: "if:iptv7"}, {Bind: "if:eth4.85"}, {Bind: "wan:wan"}}}, {Name: "B", Sources: []Source{{Bind: "if:iptv5"}, {Bind: "if:iptv4"}}}}}
	if !c.MigrateSubs() {
		t.Fatal("应有改动")
	}
	s := c.Uplinks[0].Subs
	e := c.Uplinks[1].Subs
	if s[0].ID != 8 || s[0].Dev != "eth3" || s[1].ID != 9 || s[1].Dev != "eth3.85" || e[0].Dev != "eth4.0.7" || e[1].Dev != "eth4.85" || e[2].Dev != "eth4.85.5" || c.Uplinks[2].Subs[0].Dev != "iptv4" {
		t.Fatalf("%+v %+v", s, e)
	}
	if b := c.Channels[0].Sources; b[0].Bind != "if:eth4.0.7" || b[1].Bind != "if:eth4.85" || b[2].Bind != "wan:wan" {
		t.Fatalf("%+v", b)
	}
	if b := c.Channels[1].Sources; b[0].Bind != "if:eth4.85.5" || b[1].Bind != "if:iptv4" {
		t.Fatalf("%+v", b)
	}
	if c.MigrateSubs() {
		t.Fatal("第二次不应再改")
	}
	if !IsMacvlan("eth4", c.Uplinks[1].Subs[0]) || IsMacvlan("eth3", s[1]) {
		t.Fatal("IsMacvlan")
	}
}

func TestSettingsAndStore(t *testing.T) {
	s := DefaultSettings()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if auto, every, focus := s.ThumbTiming(); !auto || every != 5*time.Minute || focus != 30*time.Second {
		t.Fatal("缩略图默认值", auto, every, focus)
	}
	bad := s
	bad.ThumbFocus = 5
	if err := bad.Validate(); !errors.Is(err, ErrOutOfRange) {
		t.Fatal("状态页截图间隔太短", err)
	}
	s.Port = 443
	if err := s.Validate(); !errors.Is(err, ErrOutOfRange) {
		t.Fatal(err)
	}
	st := Store{Path: filepath.Join(t.TempDir(), "x", "config.json")}
	c, err := st.Load()
	if err != nil || c.Settings.Port != 5678 || c.Channels == nil {
		t.Fatal(c, err)
	}
	ch := okChannel()
	ch.Validate()
	c.Channels = append(c.Channels, Channel{ID: "c1", ChannelInput: ch})
	if err := st.Save(c); err != nil {
		t.Fatal(err)
	}
	c2, err := st.Load()
	if err != nil || !reflect.DeepEqual(c, c2) {
		t.Fatalf("读回不一致 %v", err)
	}
}

func TestBatchValidate(t *testing.T) {
	g := "  央视 "
	in := BatchInput{IDs: []string{"a"}, Group: &g}
	if err := in.Validate(); err != nil || *in.Group != "央视" {
		t.Fatal(err)
	}
	if err := (&BatchInput{IDs: []string{"a"}}).Validate(); err == nil {
		t.Fatal("没有要改的字段")
	}
	r := "x"
	if err := (&BatchInput{IDs: []string{"a"}, Run: &r}).Validate(); err == nil {
		t.Fatal("运行方式")
	}
}
