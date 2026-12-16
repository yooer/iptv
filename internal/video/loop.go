package video

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"time"

	"iptv/internal/ts"
)

const (
	mask33   = 1<<33 - 1
	chunkMax = 64 << 10 // 一次交出最多 64 KB
	// 送出时间和应送时间差太多（文件里时间戳跳变、机器卡顿）时重新对齐，不一下子塞一大段或长时间不送
	reanchor = 2 * time.Second
)

// Loop 把视频文件循环播放成直播流，一直运行到 ctx 取消或文件读不了。w 拿到的切片归它所有。
//
// 匀速：有 PCR 时按 PCR 送出（和直播源一样），没有时按平均码率。
// 接缝：第 k 遍的 PTS / DTS / PCR 加上 k × 一遍的时长，各 PID 的连续计数器接着上一遍往下排，播放端看不出循环。
func Loop(ctx context.Context, path string, in Info, w func([]byte)) error {
	return loop(ctx, path, in, w, time.Now, sleepCtx)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func loop(ctx context.Context, path string, in Info, w func([]byte), now func() time.Time, sleep func(context.Context, time.Duration) error) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrMissing
		}
		return ErrReadFailed.With("detail", err.Error())
	}
	defer f.Close()
	if in.Period == 0 || in.Size < 2*ts.PacketSize {
		return ErrNoTiming
	}
	r := bufio.NewReaderSize(f, 256<<10)
	periodDur := time.Duration(float64(in.Period) / 90000 * float64(time.Second))

	var cc [8192]int16
	for i := range cc {
		cc[i] = -1
	}
	out := make([]byte, 0, chunkMax+ts.PacketSize)
	flush := func() {
		if len(out) > 0 {
			w(bytes.Clone(out))
			out = out[:0]
		}
	}
	start := now()
	// pace 等到第 k 遍里 at 这个位置该送出的时间
	pace := func(due time.Duration) error {
		d := start.Add(due).Sub(now())
		if d > reanchor || d < -reanchor {
			start = now().Add(-due) // 重新对齐
			return ctx.Err()
		}
		return sleep(ctx, d)
	}

	var k uint64 // 第几遍（从 0 开始）
	var pos int64
	p := make([]byte, ts.PacketSize)
	empty := true // 这一遍有没有读到包（防止文件被截断成空时空转）
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := io.ReadFull(r, p); err != nil {
			if err != io.EOF && err != io.ErrUnexpectedEOF {
				return ErrReadFailed.With("detail", err.Error())
			}
			if empty {
				return ErrReadFailed.With("detail", "empty")
			}
			k, pos, empty = k+1, 0, true
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return ErrReadFailed.With("detail", err.Error())
			}
			r.Reset(f)
			continue
		}
		empty = false
		pos += ts.PacketSize
		if p[0] != ts.SyncByte {
			continue
		}
		off := k * in.Period
		if pcr, ok := ts.PCR(p); ok {
			setPCR(p, pcr, off)
			if in.HasPCR {
				flush()
				due := time.Duration(float64(pcrDiff(in.FirstPCR, pcr))/27e6*float64(time.Second)) + time.Duration(k)*periodDur
				if err := pace(due); err != nil {
					return err
				}
			}
		}
		shiftPES(p, off)
		// 连续计数器：带负载的包递增，不带的沿用
		pid := ts.PID(p)
		if pid != ts.NullPID {
			c := cc[pid]
			if ts.HasPayload(p) {
				c = (c + 1) & 0x0F
				cc[pid] = c
			}
			if c >= 0 {
				p[3] = p[3]&0xF0 | byte(c)
			}
		}
		out = append(out, p...)
		if len(out) >= chunkMax {
			flush()
			if !in.HasPCR { // 没有 PCR：按文件里的位置和平均码率
				due := time.Duration(float64(pos)/float64(in.Size)*float64(periodDur)) + time.Duration(k)*periodDur
				if err := pace(due); err != nil {
					return err
				}
			}
		}
	}
}

// pcrDiff 返回 b − a（PCR 在 2^33 × 300 处回绕）。
func pcrDiff(a, b uint64) uint64 {
	const wrap = (mask33 + 1) * 300
	if b >= a {
		return b - a
	}
	return b + wrap - a
}

// setPCR 把包里的 PCR 改成 pcr + off（off 为 90 kHz，PCR 的基数部分是 33 位 90 kHz、扩展部分不变）。
func setPCR(p []byte, pcr, off uint64) {
	if off == 0 {
		return
	}
	base := (pcr/300 + off) & mask33
	ext := pcr % 300
	b := p[6:12]
	b[0] = byte(base >> 25)
	b[1] = byte(base >> 17)
	b[2] = byte(base >> 9)
	b[3] = byte(base >> 1)
	b[4] = byte(base<<7) | 0x7E | byte(ext>>8)
	b[5] = byte(ext)
}

// shiftPES 把 PES 起点包里的 PTS / DTS 加上 off（90 kHz）。
func shiftPES(p []byte, off uint64) {
	if off == 0 || !ts.PUSI(p) {
		return
	}
	pl := ts.Payload(p)
	if len(pl) < 9 || pl[0] != 0 || pl[1] != 0 || pl[2] != 1 {
		return
	}
	switch sid := pl[3]; { // 没有可选 PES 头的流（填充、私有流 2 等）不处理
	case sid == 0xBC || sid == 0xBE || sid == 0xBF || sid == 0xF0 || sid == 0xF1 || sid == 0xFF || sid == 0xF2 || sid == 0xF8:
		return
	}
	flags := pl[7] >> 6
	if flags&2 != 0 && len(pl) >= 14 {
		addTS(pl[9:14], off)
	}
	if flags == 3 && len(pl) >= 19 {
		addTS(pl[14:19], off)
	}
}

// addTS 把 PES 头里 5 字节的时间戳加上 off，保留前 4 位标记和标记位。
func addTS(b []byte, off uint64) {
	v := uint64(b[0]>>1&0x07)<<30 | uint64(b[1])<<22 | uint64(b[2]>>1)<<15 | uint64(b[3])<<7 | uint64(b[4]>>1)
	v = (v + off) & mask33
	b[0] = b[0]&0xF0 | byte(v>>29)&0x0E | 1
	b[1] = byte(v >> 22)
	b[2] = byte(v>>14) | 1
	b[3] = byte(v >> 7)
	b[4] = byte(v<<1) | 1
}
