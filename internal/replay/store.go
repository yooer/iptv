// Package replay 是网关录制的回放存储：把频道的 HLS 分片按小时追加到 TS 文件，旁边一个文本索引记下每个分片的
// 开始时间、时长、位置和不连续点；回放时按时间段取分片，过期和超过空间上限时按小时整块删最旧的。
//
// 目录：<Root>/<频道 ID>/<UTC 年月日时>.ts 和同名 .idx；索引每行 “开始毫秒 时长毫秒 偏移 长度 不连续(0/1)”。
// 分片由切片器在关键帧处切开、开头带 PAT/PMT，回放时从任意分片开始都能解码。
//
// 写入：每个频道一个写入 goroutine，分片（几百 KB 到几 MB）一次写入，不每包写、不 fsync，由系统合并刷盘，
// 少和日志、监控抢硬盘；队列满（硬盘太慢）时丢弃分片，回放时这一段是空缺。
package replay

import (
	"bufio"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// hourFmt 是文件名里的小时（UTC）。
const hourFmt = "2006010215"

// queueLen 是每个频道写入队列的分片数（4 秒一片约 2 分钟）。
const queueLen = 32

// Piece 是一个录下来的分片。
type Piece struct {
	Start time.Time
	Dur   time.Duration
	Hour  string // 所在小时文件（hourFmt）
	Off   int64
	Len   int64
	Disc  bool // 前面有不连续点（断流、换源）
}

// End 返回分片结束时间。
func (p Piece) End() time.Time { return p.Start.Add(p.Dur) }

type item struct {
	data  []byte
	start time.Time
	dur   time.Duration
	disc  bool
}

// Store 是回放存储。Root 为空时不录制。
type Store struct {
	mu   sync.Mutex
	root string
	recs map[string]*rec
	// Dropped 统计因硬盘跟不上丢掉的分片数（按频道）
	dropped map[string]int
}

type rec struct {
	q    chan item
	done chan struct{}
}

// New 创建存储。
func New() *Store { return &Store{recs: map[string]*rec{}, dropped: map[string]int{}} }

// Root 返回当前目录（空表示不录制）。
func (s *Store) Root() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.root
}

// SetRoot 换目录（数据盘出现或消失、允许 / 不允许用系统盘）：正在写的都停下，之后写到新目录。空表示不录制。
func (s *Store) SetRoot(dir string) {
	s.mu.Lock()
	if dir == s.root {
		s.mu.Unlock()
		return
	}
	old := s.recs
	s.recs, s.root = map[string]*rec{}, dir
	s.mu.Unlock()
	for _, r := range old {
		close(r.q)
		<-r.done
	}
}

// Add 交给频道的写入队列（不阻塞；目录为空时丢弃）。
func (s *Store) Add(id string, data []byte, start time.Time, dur time.Duration, disc bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == "" || len(data) == 0 {
		return
	}
	r := s.recs[id]
	if r == nil {
		r = &rec{q: make(chan item, queueLen), done: make(chan struct{})}
		s.recs[id] = r
		go s.write(filepath.Join(s.root, id), r)
	}
	select {
	case r.q <- item{data: data, start: start, dur: dur, disc: disc}:
	default:
		s.dropped[id]++
	}
}

// Stop 停止一个频道的写入（关了录制、删了频道）。
func (s *Store) Stop(id string) {
	s.mu.Lock()
	r := s.recs[id]
	delete(s.recs, id)
	s.mu.Unlock()
	if r != nil {
		close(r.q)
		<-r.done
	}
}

// Clear 删掉一个频道已录的全部录像，返回删掉的字节数。正在录的先停下，之后来的分片照常写进新文件（录制不停）。
func (s *Store) Clear(id string) int64 {
	root := s.Root()
	if root == "" || id == "" || strings.ContainsAny(id, "/\\.") {
		return 0
	}
	s.Stop(id)
	dir := filepath.Join(root, id)
	var n int64
	if fs, err := os.ReadDir(dir); err == nil {
		for _, f := range fs {
			if info, err := f.Info(); err == nil {
				n += info.Size()
			}
		}
	}
	os.RemoveAll(dir)
	s.mu.Lock()
	delete(s.dropped, id)
	s.mu.Unlock()
	return n
}

// Recording 返回正在写入的频道。
func (s *Store) Recording() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.recs))
	for id := range s.recs {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Dropped 返回频道因硬盘跟不上丢掉的分片数。
func (s *Store) Dropped(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropped[id]
}

// write 是一个频道的写入循环。
func (s *Store) write(dir string, r *rec) {
	defer close(r.done)
	var (
		hour     string
		ts, idx  *os.File
		off      int64
		failedAt time.Time
	)
	closeFiles := func() {
		if ts != nil {
			ts.Close()
			idx.Close()
			ts, idx = nil, nil
		}
	}
	defer closeFiles()
	disc := true // 每次开始录（启动、换目录）第一片标不连续
	for it := range r.q {
		h := it.start.UTC().Format(hourFmt)
		if h != hour || ts == nil {
			closeFiles()
			if !failedAt.IsZero() && time.Since(failedAt) < time.Minute { // 刚失败过：一分钟内不反复重试
				continue
			}
			var err error
			ts, idx, off, err = openHour(dir, h)
			if err != nil {
				slog.Warn("回放录制：打不开文件", "dir", dir, "err", err)
				failedAt, ts = time.Now(), nil
				continue
			}
			failedAt, hour = time.Time{}, h
			disc = true
		}
		if _, err := ts.Write(it.data); err != nil {
			slog.Warn("回放录制：写入失败", "dir", dir, "err", err)
			closeFiles()
			failedAt = time.Now()
			continue
		}
		d := 0
		if it.disc || disc {
			d = 1
		}
		fmt.Fprintf(idx, "%d %d %d %d %d\n", it.start.UnixMilli(), it.dur.Milliseconds(), off, len(it.data), d)
		off += int64(len(it.data))
		disc = false
	}
}

// openHour 打开（追加）一个小时的文件，返回当前长度。索引里记的偏移以 TS 文件的实际长度为准：
// 上次异常退出时 TS 写了一半而索引没写的部分不会被引用。
func openHour(dir, h string) (*os.File, *os.File, int64, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, 0, err
	}
	ts, err := os.OpenFile(filepath.Join(dir, h+".ts"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, 0, err
	}
	idx, err := os.OpenFile(filepath.Join(dir, h+".idx"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		ts.Close()
		return nil, nil, 0, err
	}
	st, err := ts.Stat()
	if err != nil {
		ts.Close()
		idx.Close()
		return nil, nil, 0, err
	}
	return ts, idx, st.Size(), nil
}

// File 返回小时文件的路径。
func (s *Store) File(id, hour string) string {
	return filepath.Join(s.Root(), id, hour+".ts")
}

// Pieces 返回频道在 [from, to) 里（有重叠）的分片，按时间排序。
func (s *Store) Pieces(id string, from, to time.Time) []Piece {
	root := s.Root()
	if root == "" || !to.After(from) {
		return nil
	}
	dir := filepath.Join(root, id)
	var out []Piece
	// 一个分片最长约 30 秒，从开始前一小时的文件查起
	for h := from.UTC().Truncate(time.Hour).Add(-time.Hour); h.Before(to); h = h.Add(time.Hour) {
		name := h.Format(hourFmt)
		for _, p := range readIndex(filepath.Join(dir, name+".idx"), name) {
			if p.End().After(from) && p.Start.Before(to) {
				out = append(out, p)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}

// Range 是一段连续录到的时间。
type Range struct {
	Start time.Time
	End   time.Time
}

// Ranges 返回频道在 [from, to) 里录到的时间段：相邻分片之间空出超过 gap 就算中断，分成两段。
func (s *Store) Ranges(id string, from, to time.Time, gap time.Duration) []Range {
	var out []Range
	for _, p := range s.Pieces(id, from, to) {
		if n := len(out); n > 0 && !p.Start.After(out[n-1].End.Add(gap)) {
			if p.End().After(out[n-1].End) {
				out[n-1].End = p.End()
			}
			continue
		}
		out = append(out, Range{Start: p.Start, End: p.End()})
	}
	return out
}

// readIndex 读一个小时的索引；坏行（写到一半）跳过。
func readIndex(path, hour string) []Piece {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var size int64 = -1
	if st, err := os.Stat(strings.TrimSuffix(path, ".idx") + ".ts"); err == nil {
		size = st.Size()
	}
	var out []Piece
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fs := strings.Fields(sc.Text())
		if len(fs) != 5 {
			continue
		}
		var n [5]int64
		ok := true
		for i, x := range fs {
			v, err := strconv.ParseInt(x, 10, 64)
			if err != nil {
				ok = false
				break
			}
			n[i] = v
		}
		if !ok || n[3] <= 0 || (size >= 0 && n[2]+n[3] > size) {
			continue
		}
		out = append(out, Piece{Start: time.UnixMilli(n[0]), Dur: time.Duration(n[1]) * time.Millisecond, Hour: hour, Off: n[2], Len: n[3], Disc: n[4] == 1})
	}
	return out
}

// Usage 是一个频道的录制情况。
type Usage struct {
	Bytes int64
	First time.Time // 最早录到的分片的开始
	Last  time.Time // 最近一个小时文件的修改时间
	Files int
}

type hourFile struct {
	id, hour string
	at       time.Time
	size     int64
}

// scan 列出全部小时文件。
func (s *Store) scan(root string) []hourFile {
	var out []hourFile
	dirs, _ := os.ReadDir(root)
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(root, d.Name()))
		sizes := map[string]int64{}
		for _, f := range files {
			name := f.Name()
			ext := filepath.Ext(name)
			if ext != ".ts" && ext != ".idx" {
				continue
			}
			h := strings.TrimSuffix(name, ext)
			if _, err := time.Parse(hourFmt, h); err != nil {
				continue
			}
			if info, err := f.Info(); err == nil {
				sizes[h] += info.Size()
			}
		}
		for h, n := range sizes {
			at, _ := time.Parse(hourFmt, h)
			out = append(out, hourFile{id: d.Name(), hour: h, at: at, size: n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at.Before(out[j].at) })
	return out
}

// Clean 删掉 keep 之外的频道目录、早于 before 的小时文件，再按最旧的先删直到总量不超过 limit（字节，0 不限）。
// 返回各频道的录制情况和总量。正在写的小时文件也可能被删（总量超了）：写入循环会在下一个小时重新建文件。
func (s *Store) Clean(keep map[string]bool, before time.Time, limit int64) (map[string]Usage, int64) {
	root := s.Root()
	use := map[string]Usage{}
	if root == "" {
		return use, 0
	}
	if dirs, err := os.ReadDir(root); err == nil {
		for _, d := range dirs {
			if d.IsDir() && !keep[d.Name()] {
				s.Stop(d.Name())
				os.RemoveAll(filepath.Join(root, d.Name()))
			}
		}
	}
	files := s.scan(root)
	var total int64
	for _, f := range files {
		total += f.size
	}
	cur := time.Now().UTC().Truncate(time.Hour)
	kept := files[:0]
	for _, f := range files {
		// 过期：整个小时都早于 before；超量：从最旧的删（当前小时不删，除非只剩它）
		if !f.at.Add(time.Hour).After(before) || (limit > 0 && total > limit && f.at.Before(cur)) {
			removeHour(root, f)
			total -= f.size
			continue
		}
		kept = append(kept, f)
	}
	for _, f := range kept {
		u := use[f.id]
		u.Bytes += f.size
		u.Files++
		if u.First.IsZero() || f.at.Before(u.First) {
			u.First = f.at
		}
		if st, err := os.Stat(filepath.Join(root, f.id, f.hour+".ts")); err == nil && st.ModTime().After(u.Last) {
			u.Last = st.ModTime()
		}
		use[f.id] = u
	}
	for id, u := range use { // 最早一个小时文件里第一个分片的开始，“最早能看”精确到秒
		if ps := readIndex(filepath.Join(root, id, u.First.UTC().Format(hourFmt)+".idx"), ""); len(ps) > 0 {
			u.First = ps[0].Start
			use[id] = u
		}
	}
	return use, total
}

func removeHour(root string, f hourFile) {
	os.Remove(filepath.Join(root, f.id, f.hour+".ts"))
	os.Remove(filepath.Join(root, f.id, f.hour+".idx"))
}
