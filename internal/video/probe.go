// Package video 管理本地视频文件，并把它循环播放成直播流（酒店欢迎片、宣传片频道）。
//
// 文件统一保存为 TS（MP4 上传时在 Go 里转成 TS，只支持 H.264 + AAC）；播放时按 PCR 匀速送出，
// 每放完一遍，PTS / DTS / PCR 加上一遍的时长、连续计数器接着往下排，机顶盒看到的是一路不间断的直播流。
// 不转码：文件本身就要是机顶盒能放的编码。
package video

import (
	"bufio"
	"io"
	"os"

	"iptv/internal/ts"
	"iptv/pkg/apierr"
)

// 错误码 iptv.video_*。
var (
	ErrNotTS      = apierr.New("iptv.video_not_ts", "不是 TS 或 MP4 视频文件")
	ErrNoMedia    = apierr.New("iptv.video_no_media", "视频文件里没有能播放的音视频")
	ErrTooShort   = apierr.New("iptv.video_too_short", "视频太短（至少 1 秒）")
	ErrNoTiming   = apierr.New("iptv.video_no_timing", "视频文件没有时间戳，无法匀速播放")
	ErrMP4Codec   = apierr.New("iptv.video_mp4_codec", "MP4 文件只支持 H.264 视频 + AAC 音频，其他编码请先转成 TS 文件再上传")
	ErrMP4        = apierr.New("iptv.video_mp4", "MP4 文件格式不正确或已损坏")
	ErrEncrypted  = apierr.New("iptv.video_encrypted", "不支持加密的视频文件")
	ErrMissing    = apierr.New("iptv.video_missing", "视频文件不存在（可能已被删除）")
	ErrReadFailed = apierr.New("iptv.video_read", "读取视频文件失败")
)

// Info 是视频文件的信息（探测得到，随文件保存）。
type Info struct {
	Duration float64 `json:"duration"`         // 一遍的时长（秒）
	Video    string  `json:"video,omitempty"`  // h264 / hevc / mpeg2 / mpeg1，空为没有视频
	Audio    string  `json:"audio,omitempty"`  // aac / aac_latm / mpeg / ac3 / eac3 / other，空为没有音频
	Bitrate  int64   `json:"bitrate"`          // 平均码率 bit/s
	Width    int     `json:"width,omitempty"`  // MP4 转换时才知道
	Height   int     `json:"height,omitempty"` //
	Period   uint64  `json:"period"`           // 一遍的时长（90 kHz），循环时时间戳加上它
	FirstPCR uint64  `json:"first_pcr"`        // 第一个 PCR（27 MHz），匀速送出的起点
	HasPCR   bool    `json:"has_pcr"`          // 没有 PCR 时按平均码率送出
	Size     int64   `json:"size"`             // 字节
}

// videoCodec、audioCodec 把 PMT 的 stream_type 换成名称。
func videoCodec(t byte) string {
	switch t {
	case ts.StreamH264:
		return "h264"
	case ts.StreamHEVC:
		return "hevc"
	case ts.StreamMPEG2:
		return "mpeg2"
	case 0x01:
		return "mpeg1"
	}
	return ""
}

func audioCodec(t byte) string {
	switch t {
	case 0x0F:
		return "aac"
	case 0x11:
		return "aac_latm"
	case 0x03, 0x04:
		return "mpeg"
	case 0x81:
		return "ac3"
	case 0x87:
		return "eac3"
	case 0x06: // 私有数据：AC-3 / 字幕等，要看描述符；能放的机顶盒自己会认
		return "other"
	}
	return ""
}

// ptsDiff 返回 b − a（33 位回绕）。
func ptsDiff(a, b uint64) uint64 { return (b - a) & (1<<33 - 1) }

// ProbeTS 读完整个 TS 文件，得到节目、编码、时长和匀速送出需要的参数。
func ProbeTS(path string) (Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return Info{}, ErrReadFailed.With("detail", err.Error())
	}
	defer f.Close()
	st, _ := f.Stat()
	r := bufio.NewReaderSize(f, 256<<10)
	p := make([]byte, ts.PacketSize)
	var (
		in        = Info{Size: st.Size()}
		pmtPID    uint16
		prog      *ts.Program
		n         int
		scrambled int
		// 时长用主要的流（有视频用视频，否则第一个音频）的 PTS 范围；B 帧时 PTS 不单调，取最小、最大
		minPTS, maxPTS = map[uint16]uint64{}, map[uint16]uint64{}
		pes            = map[uint16]int{}
		lastPES        = map[uint16][]byte{} // 音频：最后一个 PES 的数据（算它有多长）
	)
	for {
		if _, err := io.ReadFull(r, p); err != nil {
			break
		}
		n++
		if p[0] != ts.SyncByte {
			if n <= 2 {
				return Info{}, ErrNotTS
			}
			continue // 个别坏包跳过
		}
		if p[3]&0xC0 != 0 {
			scrambled++
		}
		pid := ts.PID(p)
		switch {
		case pid == 0:
			if v := ts.ParsePAT(p); v != 0 {
				pmtPID = v
			}
		case pmtPID != 0 && pid == pmtPID && prog == nil:
			prog = ts.ParsePMT(p, pid)
		}
		if pcr, ok := ts.PCR(p); ok && !in.HasPCR {
			in.FirstPCR, in.HasPCR = pcr, true
		}
		if prog != nil && audioCodec(prog.PIDs[pid]) != "" {
			if ts.PUSI(p) {
				lastPES[pid] = append(lastPES[pid][:0], esStart(p)...)
			} else if b := ts.Payload(p); b != nil && len(lastPES[pid]) < 64<<10 {
				lastPES[pid] = append(lastPES[pid], b...)
			}
		}
		if v, ok := ts.PTS(p); ok {
			if _, seen := minPTS[pid]; !seen {
				minPTS[pid], maxPTS[pid] = v, v
			} else {
				if ptsDiff(v, minPTS[pid]) < 1<<32 && v != minPTS[pid] { // v 在 min 之前
					minPTS[pid] = v
				}
				if ptsDiff(maxPTS[pid], v) < 1<<32 {
					maxPTS[pid] = v
				}
			}
			pes[pid]++
		}
	}
	if n < 2 {
		return Info{}, ErrNotTS
	}
	if scrambled > n/10 {
		return Info{}, ErrEncrypted
	}
	if prog == nil {
		return Info{}, ErrNoMedia
	}
	main := uint16(0)
	if prog.VideoPID != 0 && pes[prog.VideoPID] > 1 {
		main = prog.VideoPID
		in.Video = videoCodec(prog.VideoType)
	}
	for pid, t := range prog.PIDs {
		if a := audioCodec(t); a != "" && pes[pid] > 0 && (in.Audio == "" || in.Audio == "other") {
			in.Audio = a
			if main == 0 && pes[pid] > 1 {
				main = pid
			}
		}
	}
	if main == 0 {
		return Info{}, ErrNoMedia
	}
	// 一遍的时长：各路音视频自己的时长（PTS 范围 + 最后一帧的时长）里最长的。
	// 只按视频算时，音频比视频长一点的文件在接缝处会重叠；取最长的，其他路在接缝处最多空出不到一帧
	var span uint64
	for pid := range prog.PIDs {
		if pes[pid] < 2 {
			continue
		}
		own := ptsDiff(minPTS[pid], maxPTS[pid])
		last := own / uint64(pes[pid]-1) // 最后一帧（一个 PES）的时长：视频按平均帧间隔
		if d, ok := audioDuration(prog.PIDs[pid], lastPES[pid]); ok {
			last = d // 音频一个 PES 常装好几帧，按帧头算准
		}
		if own += last; own > span {
			span = own
		}
	}
	in.Period = span
	in.Duration = float64(span) / 90000
	if in.Duration < 1 {
		return Info{}, ErrTooShort
	}
	in.Bitrate = int64(float64(in.Size*8) / in.Duration)
	return in, nil
}

// esStart 返回 PES 起点包里 PES 头之后的数据。
func esStart(p []byte) []byte {
	pl := ts.Payload(p)
	if len(pl) < 9 || pl[0] != 0 || pl[1] != 0 || pl[2] != 1 || 9+int(pl[8]) > len(pl) {
		return nil
	}
	return pl[9+int(pl[8]):]
}

// audioDuration 数一个音频 PES 里的帧，返回时长（90 kHz）。认得 AAC（ADTS）、MPEG 音频、AC-3。
func audioDuration(t byte, b []byte) (uint64, bool) {
	var samples, rate uint64
	for len(b) >= 7 {
		var n int
		var spf, sr uint64
		switch t {
		case 0x0F: // ADTS
			if b[0] != 0xFF || b[1]&0xF6 != 0xF0 {
				return 0, false
			}
			sr = adtsRates[(b[2]>>2)&0x0F]
			spf = 1024 * uint64(b[6]&0x03+1)
			n = int(b[3]&0x03)<<11 | int(b[4])<<3 | int(b[5])>>5
		case 0x03, 0x04: // MPEG-1/2 Layer I/II/III
			if b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
				return 0, false
			}
			ver, layer := (b[1]>>3)&0x03, (b[1]>>1)&0x03
			br, sri, pad := int(b[2]>>4), int(b[2]>>2&0x03), int(b[2]>>1&0x01)
			if layer == 0 || br == 0 || br == 15 || sri == 3 || ver == 1 {
				return 0, false
			}
			sr = []uint64{44100, 48000, 32000}[sri]
			if ver != 3 {
				sr /= 2
				if ver == 0 {
					sr /= 2
				}
			}
			kbps := mpaBitrate(ver == 3, layer, br)
			switch layer {
			case 3: // Layer I
				spf = 384
				n = (12*kbps*1000/int(sr) + pad) * 4
			case 2: // Layer II
				spf = 1152
				n = 144*kbps*1000/int(sr) + pad
			default: // Layer III
				spf = 1152
				if ver != 3 {
					spf = 576
				}
				n = int(spf)/8*kbps*1000/int(sr) + pad
			}
		case 0x81: // AC-3
			if b[0] != 0x0B || b[1] != 0x77 {
				return 0, false
			}
			fscod, frm := b[4]>>6, int(b[4]&0x3F)
			if fscod == 3 || frm >= 38 {
				return 0, false
			}
			sr = []uint64{48000, 44100, 32000}[fscod]
			spf = 1536
			n = ac3Words[fscod][frm/2] * 2
			if fscod == 1 && frm%2 == 1 {
				n += 2
			}
		default:
			return 0, false
		}
		if n <= 0 || sr == 0 {
			return 0, false
		}
		if rate != 0 && rate != sr {
			return 0, false
		}
		rate = sr
		samples += spf
		if n > len(b) {
			break // 最后一帧不完整也算上
		}
		b = b[n:]
	}
	if samples == 0 || rate == 0 {
		return 0, false
	}
	return samples * 90000 / rate, true
}

var adtsRates = [16]uint64{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

// mpaBitrate 返回 MPEG 音频的码率（kbit/s）。
func mpaBitrate(mpeg1 bool, layer byte, i int) int {
	if mpeg1 {
		switch layer {
		case 3:
			return []int{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448}[i]
		case 2:
			return []int{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384}[i]
		default:
			return []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[i]
		}
	}
	if layer == 3 {
		return []int{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256}[i]
	}
	return []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[i]
}

// ac3Words 是 AC-3 每帧的 16 位字数（按采样率 48k / 44.1k / 32k 和 frmsizecod/2）。
var ac3Words = [3][19]int{
	{64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384, 448, 512, 640, 768, 896, 1024, 1152, 1280},
	{69, 87, 104, 121, 139, 174, 208, 243, 278, 348, 417, 487, 557, 696, 835, 975, 1114, 1253, 1393},
	{96, 120, 144, 168, 192, 240, 288, 336, 384, 480, 576, 672, 768, 960, 1152, 1344, 1536, 1728, 1920},
}
