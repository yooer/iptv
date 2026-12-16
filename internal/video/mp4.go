package video

import (
	"bufio"
	"encoding/binary"
	"os"

	"github.com/abema/go-mp4"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/mpeg4audio"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts"
	tscodecs "github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts/codecs"
)

// IsMP4 看文件头判断是不是 MP4（第 4–8 字节是 ftyp / moov 等盒子类型）。
func IsMP4(head []byte) bool {
	if len(head) < 8 {
		return false
	}
	switch string(head[4:8]) {
	case "ftyp", "moov", "mdat", "free", "skip", "wide":
		return true
	}
	return false
}

// mp4Sample 是 MP4 里的一个采样（一帧视频或一帧 AAC）。
type mp4Sample struct {
	off      int64
	size     uint32
	dts, pts int64 // 轨道时间单位
}

// samples 按块表算出每个采样在文件里的位置和时间戳。
func samples(t *mp4.Track) []mp4Sample {
	out := make([]mp4Sample, 0, len(t.Samples))
	si := 0
	var dts int64
	for _, c := range t.Chunks {
		off := int64(c.DataOffset)
		for j := uint32(0); j < c.SamplesPerChunk && si < len(t.Samples); j++ {
			s := t.Samples[si]
			out = append(out, mp4Sample{off: off, size: s.Size, dts: dts, pts: dts + s.CompositionTimeOffset})
			off += int64(s.Size)
			dts += int64(s.TimeDelta)
			si++
		}
	}
	return out
}

// ConvertMP4 把 MP4（H.264 视频 + AAC 音频，至少有一路）转成 TS 写到 dst。不解码，只改封装。
func ConvertMP4(src, dst string) (width, height int, err error) {
	f, err := os.Open(src)
	if err != nil {
		return 0, 0, ErrReadFailed.With("detail", err.Error())
	}
	defer f.Close()
	info, err := mp4.Probe(f)
	if err != nil {
		return 0, 0, ErrMP4
	}
	var vt, at *mp4.Track
	for _, t := range info.Tracks {
		if t.Encrypted {
			return 0, 0, ErrEncrypted
		}
		switch {
		case t.Codec == mp4.CodecAVC1 && vt == nil:
			vt = t
		case t.Codec == mp4.CodecMP4A && at == nil && t.MP4A != nil && t.MP4A.OTI == 0x40:
			at = t
		}
	}
	if vt == nil && at == nil {
		return 0, 0, ErrMP4Codec
	}

	var tracks []*mpegts.Track
	var vTrack, aTrack *mpegts.Track
	var sps, pps []byte
	lenSize := 4
	if vt != nil {
		boxes, err := mp4.ExtractBoxWithPayload(f, nil, mp4.BoxPath{mp4.BoxTypeMoov(), mp4.BoxTypeTrak(), mp4.BoxTypeMdia(), mp4.BoxTypeMinf(),
			mp4.BoxTypeStbl(), mp4.BoxTypeStsd(), mp4.BoxTypeAvc1(), mp4.BoxTypeAvcC()})
		if err != nil || len(boxes) == 0 {
			return 0, 0, ErrMP4
		}
		cfg, ok := boxes[0].Payload.(*mp4.AVCDecoderConfiguration)
		if !ok || len(cfg.SequenceParameterSets) == 0 || len(cfg.PictureParameterSets) == 0 {
			return 0, 0, ErrMP4
		}
		sps, pps = cfg.SequenceParameterSets[0].NALUnit, cfg.PictureParameterSets[0].NALUnit
		lenSize = int(cfg.LengthSizeMinusOne) + 1
		if vt.AVC != nil {
			width, height = int(vt.AVC.Width), int(vt.AVC.Height)
		}
		vTrack = &mpegts.Track{Codec: &tscodecs.H264{}}
		tracks = append(tracks, vTrack)
	}
	if at != nil {
		boxes, err := mp4.ExtractBoxWithPayload(f, nil, mp4.BoxPath{mp4.BoxTypeMoov(), mp4.BoxTypeTrak(), mp4.BoxTypeMdia(), mp4.BoxTypeMinf(),
			mp4.BoxTypeStbl(), mp4.BoxTypeStsd(), mp4.BoxTypeMp4a(), mp4.BoxTypeEsds()})
		if err != nil || len(boxes) == 0 {
			return 0, 0, ErrMP4
		}
		esds, ok := boxes[0].Payload.(*mp4.Esds)
		var asc []byte
		if ok {
			for _, d := range esds.Descriptors {
				if d.Tag == mp4.DecSpecificInfoTag {
					asc = d.Data
				}
			}
		}
		var cfg mpeg4audio.AudioSpecificConfig
		if len(asc) == 0 || cfg.Unmarshal(asc) != nil {
			return 0, 0, ErrMP4
		}
		aTrack = &mpegts.Track{Codec: &tscodecs.MPEG4Audio{Config: cfg}}
		tracks = append(tracks, aTrack)
	}

	out, err := os.Create(dst)
	if err != nil {
		return 0, 0, ErrReadFailed.With("detail", err.Error())
	}
	defer out.Close()
	bw := bufio.NewWriterSize(out, 256<<10)
	tw := &mpegts.Writer{W: bw, Tracks: tracks}
	if err := tw.Initialize(); err != nil {
		return 0, 0, ErrMP4
	}

	// 两路按解码时间交错写出
	var vs, as []mp4Sample
	var vScale, aScale int64 = 1, 1
	if vt != nil {
		vs, vScale = samples(vt), int64(vt.Timescale)
	}
	if at != nil {
		as, aScale = samples(at), int64(at.Timescale)
	}
	if vScale <= 0 || aScale <= 0 {
		return 0, 0, ErrMP4
	}
	to90 := func(v, scale int64) int64 { return v/scale*90000 + v%scale*90000/scale }
	buf := make([]byte, 0, 1<<20)
	read := func(s mp4Sample) ([]byte, error) {
		if s.size > 64<<20 {
			return nil, ErrMP4
		}
		buf = buf[:s.size]
		if _, err := f.ReadAt(buf, s.off); err != nil {
			return nil, ErrMP4
		}
		return buf, nil
	}
	// 时间戳从 0.7 秒开始（PTS 不为负，给 B 帧的 PTS − DTS 留余量）
	const start = 63000
	vi, ai := 0, 0
	for vi < len(vs) || ai < len(as) {
		useVideo := ai >= len(as) || (vi < len(vs) && to90(vs[vi].dts, vScale) <= to90(as[ai].dts, aScale))
		if useVideo {
			s := vs[vi]
			vi++
			b, err := read(s)
			if err != nil {
				return 0, 0, err
			}
			au, idr := splitAVCC(b, lenSize)
			if len(au) == 0 {
				continue
			}
			if idr {
				au = append([][]byte{sps, pps}, au...)
			}
			if err := tw.WriteH264(vTrack, start+to90(s.pts, vScale), start+to90(s.dts, vScale), au); err != nil {
				return 0, 0, ErrMP4
			}
		} else {
			s := as[ai]
			ai++
			b, err := read(s)
			if err != nil {
				return 0, 0, err
			}
			if err := tw.WriteMPEG4Audio(aTrack, start+to90(s.pts, aScale), [][]byte{append([]byte(nil), b...)}); err != nil {
				return 0, 0, ErrMP4
			}
		}
	}
	if err := bw.Flush(); err != nil {
		return 0, 0, ErrReadFailed.With("detail", err.Error())
	}
	return width, height, out.Close()
}

// splitAVCC 把 MP4 里“长度 + NAL”的采样拆成 NAL，返回是否含 IDR。参数集另外从 avcC 补，采样里自带的丢掉。
func splitAVCC(b []byte, lenSize int) ([][]byte, bool) {
	var out [][]byte
	idr := false
	for len(b) >= lenSize {
		var n int
		switch lenSize {
		case 1:
			n = int(b[0])
		case 2:
			n = int(binary.BigEndian.Uint16(b))
		case 3:
			n = int(b[0])<<16 | int(b[1])<<8 | int(b[2])
		default:
			n = int(binary.BigEndian.Uint32(b))
		}
		b = b[lenSize:]
		if n <= 0 || n > len(b) {
			break
		}
		nal := append([]byte(nil), b[:n]...)
		b = b[n:]
		switch h264.NALUType(nal[0] & 0x1F) {
		case h264.NALUTypeSPS, h264.NALUTypePPS, h264.NALUTypeAccessUnitDelimiter:
			continue
		case h264.NALUTypeIDR:
			idr = true
		}
		out = append(out, nal)
	}
	return out, idr
}
