package conf

import (
	"errors"
	"testing"
)

// 直连频道：只能一个 http/https/rtsp 地址；线路、组播输出清掉（用户 2026-12-08）
func TestDirectValidate(t *testing.T) {
	ok := ChannelInput{Name: "CCTV1", Direct: true, Multicast: true, McAddr: "239.1.1.1",
		Sources: []Source{{URL: " http://10.0.0.1/PLTV/88888888/224/3221225618/index.m3u8 ", Bind: "wan:wan_2"}}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if ok.Multicast || ok.McAddr != "" || ok.Sources[0].Bind != "" || ok.Sources[0].URL[0] != 'h' {
		t.Fatalf("应清掉组播和线路：%+v", ok)
	}
	for _, u := range []string{"rtsp://10.0.0.1:554/x", "https://x/1.ts"} {
		in := ChannelInput{Name: "a", Direct: true, Sources: []Source{{URL: u}}}
		if err := in.Validate(); err != nil {
			t.Fatal(u, err)
		}
	}
	for _, srcs := range [][]Source{
		{{URL: "rtp://239.3.1.1:8000"}},                  // 组播
		{{URL: "udp://@10.0.0.1:5000"}},                  // UDP
		{{URL: "video://0123456789ab"}},                  // 网关上的视频文件
		{{URL: "http://x/1.ts"}, {URL: "http://x/2.ts"}}, // 备用源没有意义
	} {
		in := ChannelInput{Name: "a", Direct: true, Sources: srcs}
		if err := in.Validate(); !errors.Is(err, ErrDirectSource) {
			t.Errorf("%v 应报 direct_source，得到 %v", srcs, err)
		}
	}
}
