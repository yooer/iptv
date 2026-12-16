package source

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"

	"iptv/internal/ts/tsgen"
	"iptv/pkg/apierr"
)

// rtspServer 是测试用的 RTSP 服务器：只放一路流，status 不为 0 时 DESCRIBE 回这个状态。
type rtspServer struct {
	srv    *gortsplib.Server
	stream *gortsplib.ServerStream
	status base.StatusCode
	mu     sync.Mutex
	plays  int
}

func (h *rtspServer) OnDescribe(*gortsplib.ServerHandlerOnDescribeCtx) (*base.Response, *gortsplib.ServerStream, error) {
	if h.status != 0 {
		return &base.Response{StatusCode: h.status}, nil, nil
	}
	return &base.Response{StatusCode: base.StatusOK}, h.stream, nil
}

func (h *rtspServer) OnSetup(*gortsplib.ServerHandlerOnSetupCtx) (*base.Response, *gortsplib.ServerStream, error) {
	return &base.Response{StatusCode: base.StatusOK}, h.stream, nil
}

func (h *rtspServer) OnPlay(*gortsplib.ServerHandlerOnPlayCtx) (*base.Response, error) {
	h.mu.Lock()
	h.plays++
	h.mu.Unlock()
	return &base.Response{StatusCode: base.StatusOK}, nil
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// startRTSP 起服务器（只开 TCP 传输），返回地址。
func startRTSP(t *testing.T, desc *description.Session) (*rtspServer, string) {
	t.Helper()
	h := &rtspServer{}
	port := freePort(t)
	h.srv = &gortsplib.Server{Handler: h, RTSPAddress: "127.0.0.1:" + strconv.Itoa(port)}
	if err := h.srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.srv.Close)
	h.stream = &gortsplib.ServerStream{Server: h.srv, Desc: desc}
	if err := h.stream.Initialize(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.stream.Close)
	return h, "rtsp://127.0.0.1:" + strconv.Itoa(port) + "/live"
}

// pullFor 拉 d 时间，返回收到的数据和 Pull 的返回值。
func pullFor(t *testing.T, s Spec, d time.Duration) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	var mu sync.Mutex
	var got []byte
	err := Pull(ctx, s, func(b []byte) {
		mu.Lock()
		got = append(got, b...)
		mu.Unlock()
	})
	mu.Lock()
	defer mu.Unlock()
	return got, err
}

// 运营商常见的 RTSP：RTP 里直接装 TS，原样交出
func TestRTSPMPEGTS(t *testing.T) {
	tsf := &format.MPEGTS{}
	h, url := startRTSP(t, &description.Session{Medias: []*description.Media{{Type: description.MediaTypeVideo, Formats: []format.Format{tsf}}}})
	enc, err := tsf.CreateEncoder()
	if err != nil {
		t.Fatal(err)
	}
	data := (&tsgen.Gen{}).Frames(50)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := 0; ; i = (i + 7*188) % len(data) {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
			}
			end := min(i+7*188, len(data))
			var pkts [][]byte
			for p := i; p < end; p += 188 {
				pkts = append(pkts, data[p:p+188])
			}
			rp, err := enc.Encode(pkts)
			if err != nil {
				continue
			}
			for _, p := range rp {
				h.stream.WritePacketRTP(h.stream.Desc.Medias[0], p)
			}
		}
	}()
	got, err := pullFor(t, Spec{URL: url, Timeout: 2 * time.Second}, 1500*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("应一直拉到取消：%v", err)
	}
	if len(got) < 188*50 || len(got)%188 != 0 || got[0] != 0x47 {
		t.Fatalf("收到 %d 字节，应是对齐的 TS", len(got))
	}
}

// 摄像头式的 RTSP：H.264 原始码流，在这里封装成 TS（补 SPS/PPS，从关键帧开始）
func TestRTSPH264(t *testing.T) {
	raw, err := os.ReadFile("testdata/h264-64.h264")
	if err != nil {
		t.Fatal(err)
	}
	nalus := splitAnnexB(raw)
	// 按访问单元分隔符（AUD）分帧；SPS / PPS 不放进 SDP，只在码流里（测试补参数集）
	var aus [][][]byte
	for _, n := range nalus {
		if h264.NALUType(n[0]&0x1f) == h264.NALUTypeAccessUnitDelimiter {
			aus = append(aus, nil)
			continue
		}
		if len(aus) > 0 {
			aus[len(aus)-1] = append(aus[len(aus)-1], n)
		}
	}
	hf := &format.H264{PayloadTyp: 96, PacketizationMode: 1}
	h, url := startRTSP(t, &description.Session{Medias: []*description.Media{{Type: description.MediaTypeVideo, Formats: []format.Format{hf}}}})
	enc, err := hf.CreateEncoder()
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		ts := uint32(0)
		// 从中间（非关键帧）开始发：客户端要丢掉关键帧之前的帧
		for i := 5; ; i = (i + 1) % len(aus) {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
			}
			pkts, err := enc.Encode(aus[i])
			if err != nil {
				continue
			}
			for _, p := range pkts {
				p.Timestamp = ts
				h.stream.WritePacketRTP(h.stream.Desc.Medias[0], p)
			}
			ts += 3600
		}
	}()
	got, err := pullFor(t, Spec{URL: url, Timeout: 2 * time.Second}, 2*time.Second)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("应一直拉到取消：%v", err)
	}
	if len(got) == 0 || len(got)%188 != 0 {
		t.Fatalf("收到 %d 字节，应是对齐的 TS", len(got))
	}
	// 第一个视频 PES 必须是关键帧，并且前面有 SPS（00 00 00 01 67 或 00 00 01 67）
	first := firstPESPayload(got, 256)
	if first == nil {
		t.Fatal("没有视频 PES")
	}
	if !hasNAL(first, 7) || !hasNAL(first, 5) {
		t.Fatal("第一帧应带 SPS 并且是关键帧")
	}
}

// splitAnnexB 按起始码切出 NAL（mediacommon 的解析一次最多 50 个）。
func splitAnnexB(b []byte) [][]byte {
	var out [][]byte
	start := -1
	for i := 0; i+2 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			if start >= 0 {
				end := i
				if end > start && b[end-1] == 0 {
					end--
				}
				out = append(out, b[start:end])
			}
			start = i + 3
			i += 2
		}
	}
	if start >= 0 && start < len(b) {
		out = append(out, b[start:])
	}
	return out
}

// firstPESPayload 取 pid 上第一个 PES 的开头一包负载（够看前几个 NAL）。
func firstPESPayload(b []byte, pid uint16) []byte {
	for p := 0; p+188 <= len(b); p += 188 {
		pk := b[p : p+188]
		if uint16(pk[1]&0x1f)<<8|uint16(pk[2]) != pid || pk[1]&0x40 == 0 {
			continue
		}
		off := 4
		if pk[3]&0x20 != 0 {
			off += 1 + int(pk[4])
		}
		if off+9 > 188 {
			return nil
		}
		hl := int(pk[off+8])
		return pk[off+9+hl:]
	}
	return nil
}

func hasNAL(b []byte, typ byte) bool {
	for i := 0; i+3 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 && b[i+3]&0x1f == typ {
			return true
		}
	}
	return false
}

// 服务器回 401、404 等：错误码带状态
func TestRTSPStatus(t *testing.T) {
	h, url := startRTSP(t, &description.Session{Medias: []*description.Media{{Type: description.MediaTypeVideo, Formats: []format.Format{&format.MPEGTS{}}}}})
	h.status = base.StatusNotFound
	_, err := pullFor(t, Spec{URL: url, Timeout: 2 * time.Second}, 3*time.Second)
	var ae *apierr.Error
	if !errors.As(err, &ae) || ae.Code != "iptv.src_rtsp_status" || ae.Params["status"] != 404 {
		t.Fatalf("应返回 iptv.src_rtsp_status 404：%v", err)
	}
}

// 连上但一直没有数据：超时后返回“没有数据”，交给频道重连
func TestRTSPNoData(t *testing.T) {
	_, url := startRTSP(t, &description.Session{Medias: []*description.Media{{Type: description.MediaTypeVideo, Formats: []format.Format{&format.MPEGTS{}}}}})
	start := time.Now()
	_, err := pullFor(t, Spec{URL: url, Timeout: 1 * time.Second}, 5*time.Second)
	if !errors.Is(err, ErrNoData) {
		t.Fatalf("应返回没有数据：%v", err)
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("超时判断太慢：%v", d)
	}
}

// 连不上：连接失败
func TestRTSPConnect(t *testing.T) {
	_, err := pullFor(t, Spec{URL: "rtsp://127.0.0.1:" + strconv.Itoa(freePort(t)) + "/x", Timeout: time.Second}, 3*time.Second)
	if !errors.Is(err, ErrConnect) {
		t.Fatalf("应返回连接失败：%v", err)
	}
}

func TestRTSPParse(t *testing.T) {
	for _, u := range []string{"rtsp://10.0.0.1/live", "rtsp://user:pw@cam.local:8554/stream1", "rtspt://10.0.0.1/x"} {
		if k, _, err := Parse(u); err != nil || k != KindRTSP {
			t.Fatal(u, k, err)
		}
	}
	if u, tcp := rtspURL("RTSPT://h/x"); u != "rtsp://h/x" || !tcp {
		t.Fatal(u, tcp)
	}
	if to90k(48000, 48000) != 90000 || to90k(123, 90000) != 123 {
		t.Fatal("时间戳换算")
	}
}
