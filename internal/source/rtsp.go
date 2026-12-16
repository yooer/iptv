package source

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"syscall"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/bluenviron/gortsplib/v5/pkg/liberrors"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h265"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts"
	tscodecs "github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts/codecs"
	"github.com/pion/rtp"
	"golang.org/x/sys/unix"

	"iptv/pkg/apierr"
)

// RTSP 源的错误码。
var (
	ErrRTSPStatus = apierr.New("iptv.src_rtsp_status", "RTSP 服务器返回错误状态")
	ErrRTSPCodec  = apierr.New("iptv.src_rtsp_codec", "RTSP 源里没有能转发的音视频（支持 MPEG-TS、H.264、H.265、AAC、MP2/MP3、AC-3）")
)

// rtspURL 把 rtspt://（强制 TCP，VLC 等播放器的写法）换成 rtsp://，返回是否强制 TCP。
func rtspURL(raw string) (string, bool) {
	if strings.HasPrefix(strings.ToLower(raw), "rtspt://") {
		return "rtsp://" + raw[len("rtspt://"):], true
	}
	return raw, false
}

// pullRTSP 拉 RTSP 源，交出 TS 数据：
//   - 源本身是 MPEG-TS（运营商常见，RTP 负载类型 33）时原样交出；
//   - 源是 H.264 / H.265 + AAC / MP2 / AC-3（摄像头、编码器）时在这里封装成 TS（不经过 ffmpeg）。
//
// 传输方式默认 TCP（RTP 走 RTSP 连接，穿过防火墙和 NAT 不丢包、起播快）；服务器不支持 TCP 时改用 UDP。
// rtspt:// 只用 TCP。
func pullRTSP(ctx context.Context, s Spec, w func([]byte)) error {
	raw, onlyTCP := rtspURL(s.URL)
	u, err := base.ParseURL(raw)
	if err != nil {
		return ErrBadURL
	}
	err = playRTSP(ctx, s, u, gortsplib.ProtocolTCP, w)
	if !onlyTCP && ctx.Err() == nil && unsupportedTransport(err) {
		err = playRTSP(ctx, s, u, gortsplib.ProtocolUDP, w)
	}
	return err
}

// unsupportedTransport 判断服务器是否拒绝了 TCP 传输（461 Unsupported Transport）。
func unsupportedTransport(err error) bool {
	var bad liberrors.ErrClientBadStatusCode
	return errors.As(err, &bad) && bad.Code == base.StatusUnsupportedTransport
}

func playRTSP(ctx context.Context, s Spec, u *base.URL, proto gortsplib.Protocol, w func([]byte)) error {
	c := &gortsplib.Client{
		Scheme:      u.Scheme,
		Host:        u.Host,
		Protocol:    &proto,
		ReadTimeout: s.timeout(),
		UserAgent:   "zq-iptv",
	}
	if s.Device != "" {
		dev := s.Device
		bind := func(_, _ string, rc syscall.RawConn) error {
			var serr error
			if err := rc.Control(func(fd uintptr) { serr = unix.BindToDevice(int(fd), dev) }); err != nil {
				return err
			}
			return serr
		}
		d := &net.Dialer{Timeout: s.timeout(), Control: bind}
		c.DialContext = d.DialContext
		lc := &net.ListenConfig{Control: bind}
		c.ListenPacket = func(network, address string) (net.PacketConn, error) {
			return lc.ListenPacket(context.Background(), network, address)
		}
	}
	if err := c.Start(); err != nil {
		return ErrConnect.With("detail", err.Error())
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, c.Close) // 取消时关掉连接，Describe / Wait 马上返回
	defer stop()

	desc, _, err := c.Describe(u)
	if err != nil {
		return rtspErr(ctx, err)
	}
	m := &rtspMux{w: w}
	medias, err := m.setup(c, desc)
	if err != nil {
		return err
	}
	for _, md := range medias {
		if _, err := c.Setup(desc.BaseURL, md, 0, 0); err != nil {
			return rtspErr(ctx, err)
		}
	}
	for _, reg := range m.regs { // 回调只能挂在 SETUP 过的媒体上
		reg()
	}
	if _, err := c.Play(nil); err != nil {
		return rtspErr(ctx, err)
	}
	err = c.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if m.err != nil {
		return m.err
	}
	return rtspErr(ctx, err)
}

// rtspErr 把 RTSP 客户端的错误换成错误码。
func rtspErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var bad liberrors.ErrClientBadStatusCode
	if errors.As(err, &bad) {
		return ErrRTSPStatus.With("status", int(bad.Code))
	}
	var to liberrors.ErrClientTCPTimeout
	var uto liberrors.ErrClientUDPTimeout
	var nerr net.Error
	if errors.As(err, &to) || errors.As(err, &uto) || (errors.As(err, &nerr) && nerr.Timeout()) {
		return ErrNoData
	}
	if err == nil {
		return ErrNoData
	}
	return ErrConnect.With("detail", err.Error())
}

// rtspMux 把 RTSP 收到的数据整理成 TS 交出去。RTP 回调来自各路媒体自己的协程，用 mu 串起来。
type rtspMux struct {
	w   func([]byte)
	mu  sync.Mutex
	err error

	buf    bytes.Buffer
	tw     *mpegts.Writer
	vTrack *mpegts.Track
	aTrack *mpegts.Track

	h264f    *format.H264
	h265f    *format.H265
	h264dts  *h264.DTSExtractor
	h265dts  *h265.DTSExtractor
	videoOn  bool // 已经写出第一个关键帧（有视频时，音频等视频开始后再写，TS 从关键帧开始）
	hasVideo bool

	regs []func() // SETUP 之后再挂的 RTP 回调
}

// on 记下一个 RTP 回调，等媒体 SETUP 之后再挂。
func (m *rtspMux) on(c *gortsplib.Client, md *description.Media, f format.Format, cb func(*rtp.Packet)) {
	m.regs = append(m.regs, func() { c.OnPacketRTP(md, f, cb) })
}

// setup 选出要拉的媒体并挂好回调：有 MPEG-TS 就只拉它；否则拉一路视频（H.264 / H.265）和一路音频。
func (m *rtspMux) setup(c *gortsplib.Client, desc *description.Session) ([]*description.Media, error) {
	var tsf *format.MPEGTS
	if md := desc.FindFormat(&tsf); md != nil {
		dec, err := tsf.CreateDecoder()
		if err != nil {
			return nil, ErrRTSPCodec
		}
		m.on(c, md, tsf, func(pkt *rtp.Packet) {
			pkts, err := dec.Decode(pkt)
			if err != nil || len(pkts) == 0 {
				return
			}
			out := make([]byte, 0, len(pkts)*188)
			for _, p := range pkts {
				out = append(out, p...)
			}
			m.mu.Lock()
			m.w(out)
			m.mu.Unlock()
		})
		return []*description.Media{md}, nil
	}

	var medias []*description.Media
	var tracks []*mpegts.Track
	if md := desc.FindFormat(&m.h264f); md != nil {
		if err := m.onH264(c, md); err != nil {
			return nil, err
		}
		m.vTrack = &mpegts.Track{Codec: &tscodecs.H264{}}
		medias, tracks = append(medias, md), append(tracks, m.vTrack)
	} else if md := desc.FindFormat(&m.h265f); md != nil {
		if err := m.onH265(c, md); err != nil {
			return nil, err
		}
		m.vTrack = &mpegts.Track{Codec: &tscodecs.H265{}}
		medias, tracks = append(medias, md), append(tracks, m.vTrack)
	}
	m.hasVideo = m.vTrack != nil

	var aacf *format.MPEG4Audio
	var mpaf *format.MPEG1Audio
	var ac3f *format.AC3
	if md := desc.FindFormat(&aacf); md != nil && aacf.Config != nil {
		dec, err := aacf.CreateDecoder()
		if err != nil {
			return nil, ErrRTSPCodec
		}
		m.aTrack = &mpegts.Track{Codec: &tscodecs.MPEG4Audio{Config: *aacf.Config}}
		rate := int64(aacf.ClockRate())
		m.on(c, md, aacf, func(pkt *rtp.Packet) {
			pts, ok := c.PacketPTS(md, pkt)
			if !ok {
				return
			}
			aus, err := dec.Decode(pkt)
			if err != nil {
				return
			}
			m.write(func() error { return m.tw.WriteMPEG4Audio(m.aTrack, to90k(pts, rate), aus) }, false)
		})
		medias, tracks = append(medias, md), append(tracks, m.aTrack)
	} else if md := desc.FindFormat(&mpaf); md != nil {
		dec, err := mpaf.CreateDecoder()
		if err != nil {
			return nil, ErrRTSPCodec
		}
		m.aTrack = &mpegts.Track{Codec: &tscodecs.MPEG1Audio{}}
		rate := int64(mpaf.ClockRate())
		m.on(c, md, mpaf, func(pkt *rtp.Packet) {
			pts, ok := c.PacketPTS(md, pkt)
			if !ok {
				return
			}
			frames, err := dec.Decode(pkt)
			if err != nil {
				return
			}
			m.write(func() error { return m.tw.WriteMPEG1Audio(m.aTrack, to90k(pts, rate), frames) }, false)
		})
		medias, tracks = append(medias, md), append(tracks, m.aTrack)
	} else if md := desc.FindFormat(&ac3f); md != nil {
		dec, err := ac3f.CreateDecoder()
		if err != nil {
			return nil, ErrRTSPCodec
		}
		m.aTrack = &mpegts.Track{Codec: &tscodecs.AC3{SampleRate: ac3f.SampleRate, ChannelCount: ac3f.ChannelCount}}
		rate := int64(ac3f.ClockRate())
		m.on(c, md, ac3f, func(pkt *rtp.Packet) {
			pts, ok := c.PacketPTS(md, pkt)
			if !ok {
				return
			}
			frames, err := dec.Decode(pkt)
			if err != nil {
				return
			}
			m.write(func() error {
				for i, f := range frames { // 每帧 1536 个采样
					if err := m.tw.WriteAC3(m.aTrack, to90k(pts+int64(i)*1536, rate), f); err != nil {
						return err
					}
				}
				return nil
			}, false)
		})
		medias, tracks = append(medias, md), append(tracks, m.aTrack)
	}
	if len(tracks) == 0 {
		return nil, ErrRTSPCodec
	}
	m.tw = &mpegts.Writer{W: &m.buf, Tracks: tracks}
	if err := m.tw.Initialize(); err != nil {
		return nil, ErrRTSPCodec
	}
	return medias, nil
}

// write 在锁里调用 f 写 TS，再把这次写出的数据整块交出去。video 为假（音频）时，有视频的源要等视频开始。
func (m *rtspMux) write(f func() error, video bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !video && m.hasVideo && !m.videoOn {
		return
	}
	if err := f(); err != nil {
		m.buf.Reset()
		return
	}
	if m.buf.Len() > 0 {
		m.w(bytes.Clone(m.buf.Bytes())) // 分发器会保留交出去的切片
		m.buf.Reset()
	}
}

func (m *rtspMux) onH264(c *gortsplib.Client, md *description.Media) error {
	dec, err := m.h264f.CreateDecoder()
	if err != nil {
		return ErrRTSPCodec
	}
	m.on(c, md, m.h264f, func(pkt *rtp.Packet) {
		pts, ok := c.PacketPTS(md, pkt)
		if !ok {
			return
		}
		au, err := dec.Decode(pkt)
		if err != nil {
			return // 还没凑齐一帧，或丢包
		}
		m.write(func() error { return m.writeH264(au, pts) }, true)
	})
	return nil
}

// writeH264 在每个关键帧前补上 SPS / PPS（很多摄像头只在 SDP 里给一次），从第一个关键帧开始写。
func (m *rtspMux) writeH264(au [][]byte, pts int64) error {
	var out [][]byte
	idr, frame := false, false
	for _, n := range au {
		if len(n) == 0 {
			continue
		}
		switch h264.NALUType(n[0] & 0x1f) {
		case h264.NALUTypeSPS:
			m.h264f.SPS = n
			continue
		case h264.NALUTypePPS:
			m.h264f.PPS = n
			continue
		case h264.NALUTypeAccessUnitDelimiter:
			continue
		case h264.NALUTypeIDR:
			idr, frame = true, true
		case h264.NALUTypeNonIDR:
			frame = true
		}
		out = append(out, n)
	}
	if !frame {
		return nil
	}
	if idr && m.h264f.SPS != nil && m.h264f.PPS != nil {
		out = append([][]byte{m.h264f.SPS, m.h264f.PPS}, out...)
	}
	if m.h264dts == nil {
		if !idr {
			return nil
		}
		m.h264dts = &h264.DTSExtractor{}
		m.h264dts.Initialize()
	}
	dts, err := m.h264dts.Extract(out, pts)
	if err != nil {
		m.h264dts = nil // 时间戳乱了：等下一个关键帧重新开始
		return err
	}
	m.videoOn = true
	return m.tw.WriteH264(m.vTrack, pts, dts, out)
}

func (m *rtspMux) onH265(c *gortsplib.Client, md *description.Media) error {
	dec, err := m.h265f.CreateDecoder()
	if err != nil {
		return ErrRTSPCodec
	}
	m.on(c, md, m.h265f, func(pkt *rtp.Packet) {
		pts, ok := c.PacketPTS(md, pkt)
		if !ok {
			return
		}
		au, err := dec.Decode(pkt)
		if err != nil {
			return
		}
		m.write(func() error { return m.writeH265(au, pts) }, true)
	})
	return nil
}

// H.265 的 NAL 类型（mediacommon 的常量名太长，这里只用到几个）。
const (
	h265VPS = 32
	h265SPS = 33
	h265PPS = 34
	h265AUD = 35
)

func (m *rtspMux) writeH265(au [][]byte, pts int64) error {
	var out [][]byte
	irap, frame := false, false
	for _, n := range au {
		if len(n) < 2 {
			continue
		}
		switch t := (n[0] >> 1) & 0x3f; {
		case t == h265VPS:
			m.h265f.VPS = n
			continue
		case t == h265SPS:
			m.h265f.SPS = n
			continue
		case t == h265PPS:
			m.h265f.PPS = n
			continue
		case t == h265AUD:
			continue
		case t >= 16 && t <= 21: // IRAP（IDR、CRA、BLA）
			irap, frame = true, true
		case t < 32:
			frame = true
		}
		out = append(out, n)
	}
	if !frame {
		return nil
	}
	if irap && m.h265f.VPS != nil && m.h265f.SPS != nil && m.h265f.PPS != nil {
		out = append([][]byte{m.h265f.VPS, m.h265f.SPS, m.h265f.PPS}, out...)
	}
	if m.h265dts == nil {
		if !irap {
			return nil
		}
		m.h265dts = &h265.DTSExtractor{}
		m.h265dts.Initialize()
	}
	dts, err := m.h265dts.Extract(out, pts)
	if err != nil {
		m.h265dts = nil
		return err
	}
	m.videoOn = true
	return m.tw.WriteH265(m.vTrack, pts, dts, out)
}

// to90k 把 rate 时钟的时间戳换成 90 kHz（不溢出）。
func to90k(v, rate int64) int64 {
	if rate == 90000 || rate <= 0 {
		return v
	}
	return v/rate*90000 + v%rate*90000/rate
}
