// Package ffmpeg 用 ffmpeg 处理频道（封装转换、软件转码）：
//
//	拉流（Go）→ ffmpeg stdin → 处理 → ffmpeg stdout（TS）→ 分发器和 HLS 切片（Go）
//
// ffmpeg 是独立进程，只通过命令行和管道使用，不链接任何库。进程退出后按退避时间自动重启。
package ffmpeg

import (
	"bufio"
	"context"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"iptv/internal/conf"
	"iptv/internal/ts"
	"iptv/pkg/apierr"
)

// 错误码。
var (
	ErrNoFFmpeg = apierr.New("iptv.no_ffmpeg", "系统没有安装 ffmpeg")
	ErrExited   = apierr.New("iptv.ffmpeg_exited", "ffmpeg 处理异常退出")
)

// SoftThreads 是一路软件转码 x264 编码的线程数（解码、滤镜各 1 个线程），一路不会吃满全部 CPU。
// 实测（Ryzen 7 5700G，1080i → 720p，按实时速度）：不限制平均 0.54 核、峰值 4.3 核；限制后平均 0.42 核、峰值 3.3 核。
// 酒店常用的 i3 单核慢一些，一路约 0.8–1 核，同时运行的转码数（设置 max_transcode）默认 2。
var SoftThreads = 2

// 音频默认码率（kbit/s）。
var audioBitrate = map[string]int{"aac": 128, "mp2": 192, "ac3": 192}

// Args 生成处理一个频道的 ffmpeg 参数：从 stdin 读 TS，向 stdout 写 TS。
func Args(ch conf.ChannelInput) []string {
	a := []string{"-hide_banner", "-loglevel", "warning", "-nostats"}
	flags := "+genpts"
	if ch.Fix {
		flags += "+discardcorrupt"
	}
	if ch.Video == "soft" {
		a = append(a, "-threads", "1") // 解码 1 个线程
	}
	a = append(a, "-fflags", flags, "-analyzeduration", "3000000", "-probesize", "5000000", "-f", "mpegts", "-i", "pipe:0")
	// 第一路视频 + 全部音频；字幕和数据流不输出
	a = append(a, "-map", "0:v:0?", "-map", "0:a?", "-sn", "-dn")

	if ch.Video == "soft" {
		p := conf.PresetByName(ch.Preset)
		if p == nil {
			p = conf.PresetByName("720p")
		}
		vf := "yadif=0:-1:1" // 只处理标记为隔行的帧（广播源常见 1080i）
		if p.Height > 0 {
			vf += ",scale=-2:" + strconv.Itoa(p.Height)
		}
		br := strconv.Itoa(p.Bitrate) + "k"
		a = append(a, "-vf", vf, "-c:v", "libx264", "-preset", "veryfast", "-tune", "zerolatency",
			"-profile:v", "high", "-pix_fmt", "yuv420p", "-b:v", br, "-maxrate", br,
			"-bufsize", strconv.Itoa(2*p.Bitrate)+"k", "-g", "50", "-keyint_min", "25", "-sc_threshold", "0",
			"-x264-params", "threads="+strconv.Itoa(SoftThreads)+":lookahead-threads=1", "-filter_threads", "1") // 编码、滤镜线程
	} else {
		a = append(a, "-c:v", "copy")
	}

	switch ch.Audio {
	case "aac", "mp2", "ac3":
		br := ch.ABR
		if br == 0 {
			br = audioBitrate[ch.Audio]
		}
		a = append(a, "-c:a", ch.Audio, "-b:a", strconv.Itoa(br)+"k")
		if ch.AVSync {
			a = append(a, "-af", "aresample=async=1000:first_pts=0")
		}
	default:
		a = append(a, "-c:a", "copy")
	}
	return append(a, "-f", "mpegts", "-mpegts_flags", "+resend_headers", "-muxdelay", "0", "-muxpreload", "0", "pipe:1")
}

// Processor 运行一个频道的 ffmpeg 进程。实现 channel.Sink：拉到的数据写进来，处理后交给 Out。
type Processor struct {
	Bin  string   // ffmpeg 程序，默认 "ffmpeg"
	Args []string // Args(ch)
	Out  interface {
		Write([]byte)
		Reset()
	}
	BackoffMin, BackoffMax time.Duration // 默认 1 秒、30 秒
	// OnExit 在 ffmpeg 异常退出（不是 Reset 主动重启）后调用，参数是最近的错误
	OnExit func(err *apierr.Error)
	// DropSDT 送进 ffmpeg 前去掉 SDT（PID 0x11）：用户安装的第三方静态版 ffmpeg 解析节目名（字符集转换）时会崩溃，
	// 转码输出用不到原来的节目名（ffmpeg 自己写 SDT）
	DropSDT bool
	al      ts.Aligner // DropSDT 时按 TS 包对齐（只在写入的协程里用）

	in      chan chunk
	restart chan struct{}
	gen     atomic.Uint64 // 代号：Reset 时加一，排队里旧代号的数据（换源前的）丢掉，新源的数据保留

	mu       sync.Mutex
	running  bool
	restarts int
	lastErr  *apierr.Error
	dropped  uint64
	once     sync.Once
}

// chunk 是排队等送进 ffmpeg 的一段数据和它的代号。
type chunk struct {
	b   []byte
	gen uint64
}

func (p *Processor) init() {
	p.once.Do(func() {
		p.in = make(chan chunk, 1024)
		p.restart = make(chan struct{}, 1)
		if p.Bin == "" {
			p.Bin = "ffmpeg"
		}
		if p.BackoffMin == 0 {
			p.BackoffMin = time.Second
		}
		if p.BackoffMax == 0 {
			p.BackoffMax = 30 * time.Second
		}
	})
}

// Write 交给 ffmpeg 一段源数据（TS，RTP 头已在 UDP 拉流时去掉）；ffmpeg 处理不过来时丢弃。
// 排队的数据要等 ffmpeg 读走，源那边（上游 HLS 的缓冲池）可能马上复用传进来的缓冲，所以复制一份。
func (p *Processor) Write(b []byte) {
	p.init()
	if p.DropSDT {
		out := make([]byte, 0, len(b)+ts.PacketSize)
		p.al.Write(b, func(pkt []byte) {
			if ts.PID(pkt) != ts.PIDSDT {
				out = append(out, pkt...)
			}
		})
		if len(out) == 0 {
			return
		}
		b = out
	} else {
		b = append([]byte(nil), b...)
	}
	select {
	case p.in <- chunk{b, p.gen.Load()}:
	default:
		p.mu.Lock()
		p.dropped++
		p.mu.Unlock()
	}
}

// Reset 在换源或重连后调用：重启 ffmpeg，让输出的时间戳重新开始。之后写进来的是新源的数据（新代号），重启时保留。
func (p *Processor) Reset() {
	p.init()
	p.gen.Add(1)
	select {
	case p.restart <- struct{}{}:
	default:
	}
}

// Status 返回运行情况。
func (p *Processor) Status() (running bool, restarts int, lastErr *apierr.Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running, p.restarts, p.lastErr
}

// Run 运行 ffmpeg，退出后按退避时间重启，直到 ctx 取消。
func (p *Processor) Run(ctx context.Context) {
	p.init()
	if _, err := exec.LookPath(p.Bin); err != nil {
		p.setErr(ErrNoFFmpeg)
		<-ctx.Done()
		return
	}
	backoff := p.BackoffMin
	for ctx.Err() == nil {
		start := time.Now()
		reset := p.runOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		p.mu.Lock()
		p.restarts++
		p.mu.Unlock()
		if reset {
			p.Out.Reset()
			backoff = p.BackoffMin
			continue
		}
		if p.OnExit != nil {
			_, _, e := p.Status()
			p.OnExit(e)
		}
		if time.Since(start) > time.Minute { // 运行了一段时间才退出：从最短间隔重新开始
			backoff = p.BackoffMin
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, p.BackoffMax)
		p.Out.Reset()
	}
}

// runOnce 运行一次 ffmpeg；返回 true 表示是被 Reset 主动重启的。
func (p *Processor) runOnce(ctx context.Context) bool {
	select { // 退避等待期间收到的重启信号已经没用了（这次本来就是新启动），不能让它把刚启动的 ffmpeg 立刻杀掉
	case <-p.restart:
	default:
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(cctx, p.Bin, p.Args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	cmd.WaitDelay = 2 * time.Second
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		p.setErr(ErrExited.With("detail", err.Error()))
		return false
	}
	p.mu.Lock()
	p.running = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.running = false
		p.mu.Unlock()
	}()

	// 本次运行只要当前代号的数据：换源前留在队列里的旧数据在下面送进 stdin 时丢掉（新源开头的节目表和关键帧保留）
	gen := p.gen.Load()
	var wg sync.WaitGroup
	wg.Add(3)
	var tail lastLines
	go func() { // 源数据 → stdin
		defer wg.Done()
		defer stdin.Close()
		for {
			select {
			case <-cctx.Done():
				return
			case c := <-p.in:
				if c.gen != gen {
					continue
				}
				if _, err := stdin.Write(c.b); err != nil {
					cancel()
					return
				}
			}
		}
	}()
	go func() { // stdout → 输出
		defer wg.Done()
		buf := make([]byte, 64<<10)
		cleared := false
		for {
			n, err := stdout.Read(buf)
			if n > 0 && !cleared { // 重新出数据了：之前的异常退出不再显示
				cleared = true
				p.setErr(nil)
			}
			if n > 0 {
				p.Out.Write(append([]byte(nil), buf[:n]...))
			}
			if err != nil {
				cancel()
				return
			}
		}
	}()
	go func() { // 错误输出：保留最后几行
		defer wg.Done()
		tail.read(stderr)
	}()

	reset := false
	done := make(chan struct{})
	go func() {
		select {
		case <-p.restart:
			reset = true
			cancel()
		case <-cctx.Done():
		}
		close(done)
	}()
	<-cctx.Done()
	<-done
	wg.Wait()
	err := cmd.Wait()
	if !reset && ctx.Err() == nil {
		detail := tail.last()
		if detail == "" && err != nil {
			detail = err.Error()
		}
		p.setErr(ErrExited.With("detail", detail))
	}
	return reset
}

func (p *Processor) setErr(e *apierr.Error) {
	p.mu.Lock()
	p.lastErr = e
	p.mu.Unlock()
}

// lastLines 保留错误输出的最后一行有内容的文字。
type lastLines struct {
	mu   sync.Mutex
	line string
}

func (l *lastLines) read(r io.Reader) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if s := strings.TrimSpace(sc.Text()); s != "" {
			l.mu.Lock()
			if len(s) > 200 {
				s = s[:200]
			}
			l.line = s
			l.mu.Unlock()
		}
	}
}

func (l *lastLines) last() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.line
}

// Caps 是系统里 ffmpeg 的能力。
type Caps struct {
	Available bool `json:"available"` // 有 ffmpeg（封装转换、缩略图、音频转码可用）
	X264      bool `json:"x264"`      // 带 libx264 编码器（软件转码可用）；OpenWrt 官方包不带
}

// Probe 检测 ffmpeg：能不能运行、有没有 libx264 编码器。
func Probe(bin string) Caps {
	if bin == "" {
		bin = "ffmpeg"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return Caps{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "-hide_banner", "-encoders").Output()
	if err != nil {
		return Caps{}
	}
	return Caps{Available: true, X264: strings.Contains(string(out), " libx264 ")}
}
