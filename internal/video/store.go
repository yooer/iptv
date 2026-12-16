package video

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"iptv/pkg/apierr"
	"iptv/pkg/storage"
)

// 存储相关的错误码。
var (
	ErrNoDisk    = apierr.New("iptv.video_no_disk", "网关没有数据盘（公共数据分区），不能保存视频文件")
	ErrNoSpace   = apierr.New("iptv.video_no_space", "数据盘空间不够")
	ErrTooMany   = apierr.New("iptv.video_too_many", "视频文件太多")
	ErrTooBig    = apierr.New("iptv.video_too_big", "视频文件太大")
	ErrNotFound  = apierr.New("iptv.video_not_found", "视频文件不存在")
	ErrBadName   = apierr.New("iptv.video_bad_name", "名称不正确")
	ErrEmptyFile = apierr.New("iptv.video_empty", "文件是空的")
)

// 上限。
const (
	MaxVideos = 50
	MaxSize   = 8 << 30 // 单个文件 8 GB
	MaxName   = 64
	// 视频最多用到数据盘总量的这个比例（和其他模块的记录一起不超过警戒线），给日志、监控数据留空间
	maxPercent = storage.GuardPercent
)

// DefaultDir 是视频文件目录。
const DefaultDir = storage.DataDir + "/zq_iptv/videos"

// Video 是一个视频文件。
type Video struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Created int64  `json:"created"` // 上传时间（Unix 秒）
	Format  string `json:"format"`  // 上传时的格式：ts / mp4（保存时都是 TS）
	Info
}

// Space 是数据盘的空间情况。
type Space struct {
	Disk  bool   `json:"disk"`  // 有数据盘
	Total uint64 `json:"total"` // 数据盘总大小
	Free  uint64 `json:"free"`  // 视频还能用的空间（考虑警戒线）
	Used  int64  `json:"used"`  // 视频已用
}

// Store 保存视频文件和它们的信息（index.json）。
type Store struct {
	Dir string
	// Disk 判断有没有数据盘（测试替换），默认 storage.Separate(/data)
	Disk func() bool
	// Avail 返回视频还能用的字节数（测试替换），默认按数据盘警戒线算
	Avail func() uint64

	mu   sync.Mutex
	list []Video
}

// Open 读取目录里的视频列表（目录不存在时为空）。
func Open(dir string) *Store {
	s := &Store{Dir: dir}
	if b, err := os.ReadFile(filepath.Join(dir, "index.json")); err == nil {
		json.Unmarshal(b, &s.list)
	}
	// 去掉文件已经不在的
	kept := s.list[:0]
	for _, v := range s.list {
		if _, err := os.Stat(s.Path(v.ID)); err == nil {
			kept = append(kept, v)
		}
	}
	s.list = kept
	// 上次没转换完的临时文件
	if tmp, _ := filepath.Glob(filepath.Join(dir, ".up-*")); len(tmp) > 0 {
		for _, t := range tmp {
			os.Remove(t)
		}
	}
	return s
}

func (s *Store) disk() bool {
	if s.Disk != nil {
		return s.Disk()
	}
	return storage.Separate(storage.DataDir)
}

func (s *Store) avail() uint64 {
	if s.Avail != nil {
		return s.Avail()
	}
	total, used := storage.Usage(storage.DataDir)
	limit := total * maxPercent / 100
	if used >= limit {
		return 0
	}
	return limit - used
}

// Path 返回视频文件的路径。
func (s *Store) Path(id string) string { return filepath.Join(s.Dir, id+".ts") }

// List 返回全部视频（按上传时间倒序）。
func (s *Store) List() []Video {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Video(nil), s.list...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created > out[j].Created })
	return out
}

// Get 返回一个视频。
func (s *Store) Get(id string) (Video, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.list {
		if v.ID == id {
			return v, true
		}
	}
	return Video{}, false
}

// Space 返回空间情况。
func (s *Store) Space() Space {
	sp := Space{Disk: s.disk()}
	if !sp.Disk {
		return sp
	}
	if s.Avail == nil {
		sp.Total, _ = storage.Usage(storage.DataDir)
	}
	sp.Free = s.avail()
	s.mu.Lock()
	for _, v := range s.list {
		sp.Used += v.Size
	}
	s.mu.Unlock()
	return sp
}

// CleanName 规范化名称：去掉首尾空白和扩展名，不允许控制字符、逗号、#（会进频道列表文本），最多 64 字。
func CleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if ext := strings.ToLower(filepath.Ext(name)); ext == ".ts" || ext == ".mp4" || ext == ".m4v" || ext == ".mov" {
		name = strings.TrimSpace(name[:len(name)-len(ext)])
	}
	if name == "" || utf8.RuneCountInString(name) > MaxName || strings.ContainsAny(name, ",，#/\\") {
		return "", ErrBadName.With("max", MaxName)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", ErrBadName.With("max", MaxName)
		}
	}
	return name, nil
}

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Add 保存上传的文件：先写临时文件（超过空间或 8 GB 就停），MP4 转成 TS，探测时长和编码，通过后加入列表。
func (s *Store) Add(r io.Reader, name string) (Video, error) {
	name, err := CleanName(name)
	if err != nil {
		return Video{}, err
	}
	if !s.disk() {
		return Video{}, ErrNoDisk
	}
	s.mu.Lock()
	n := len(s.list)
	s.mu.Unlock()
	if n >= MaxVideos {
		return Video{}, ErrTooMany.With("max", MaxVideos)
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return Video{}, ErrNoDisk
	}
	avail := s.avail()
	if avail < 16<<20 {
		return Video{}, ErrNoSpace.With("free", avail)
	}
	limit := min(uint64(MaxSize), avail)
	id := newID()
	tmp := filepath.Join(s.Dir, ".up-"+id)
	defer os.Remove(tmp)
	f, err := os.Create(tmp)
	if err != nil {
		return Video{}, ErrReadFailed.With("detail", err.Error())
	}
	written, err := io.Copy(f, io.LimitReader(r, int64(limit)+1))
	cerr := f.Close()
	if err != nil {
		return Video{}, ErrReadFailed.With("detail", err.Error())
	}
	if cerr != nil {
		if errors.Is(cerr, syscall.ENOSPC) {
			return Video{}, ErrNoSpace.With("free", avail)
		}
		return Video{}, ErrReadFailed.With("detail", cerr.Error())
	}
	if written == 0 {
		return Video{}, ErrEmptyFile
	}
	if uint64(written) > limit {
		if limit < MaxSize {
			return Video{}, ErrNoSpace.With("free", avail)
		}
		return Video{}, ErrTooBig.With("max", int64(MaxSize))
	}

	head := make([]byte, 8)
	if hf, err := os.Open(tmp); err == nil {
		io.ReadFull(hf, head)
		hf.Close()
	}
	v := Video{ID: id, Name: name, Created: time.Now().Unix(), Format: "ts"}
	dst := s.Path(id)
	if IsMP4(head) {
		v.Format = "mp4"
		if uint64(written)*11/10 > s.avail() { // 转换出的 TS 比 MP4 大一点
			return Video{}, ErrNoSpace.With("free", s.avail())
		}
		w, h, err := ConvertMP4(tmp, dst)
		if err != nil {
			os.Remove(dst)
			return Video{}, err
		}
		v.Width, v.Height = w, h
	} else if err := os.Rename(tmp, dst); err != nil {
		return Video{}, ErrReadFailed.With("detail", err.Error())
	}
	info, err := ProbeTS(dst)
	if err != nil {
		os.Remove(dst)
		return Video{}, err
	}
	info.Width, info.Height = v.Width, v.Height
	v.Info = info

	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, v)
	if err := s.saveLocked(); err != nil {
		s.list = s.list[:len(s.list)-1]
		os.Remove(dst)
		return Video{}, err
	}
	return v, nil
}

// Rename 改名称。
func (s *Store) Rename(id, name string) (Video, error) {
	name, err := CleanName(name)
	if err != nil {
		return Video{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.list {
		if s.list[i].ID == id {
			old := s.list[i].Name
			s.list[i].Name = name
			if err := s.saveLocked(); err != nil {
				s.list[i].Name = old
				return Video{}, err
			}
			return s.list[i], nil
		}
	}
	return Video{}, ErrNotFound
}

// Delete 删除视频文件（是否被频道使用由调用方先检查）。
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, v := range s.list {
		if v.ID == id {
			s.list = append(s.list[:i], s.list[i+1:]...)
			if err := s.saveLocked(); err != nil {
				s.list = append(s.list[:i], append([]Video{v}, s.list[i:]...)...)
				return err
			}
			os.Remove(s.Path(id))
			return nil
		}
	}
	return ErrNotFound
}

func (s *Store) saveLocked() error {
	b, _ := json.MarshalIndent(s.list, "", " ")
	tmp := filepath.Join(s.Dir, ".index.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return ErrReadFailed.With("detail", err.Error())
	}
	if err := os.Rename(tmp, filepath.Join(s.Dir, "index.json")); err != nil {
		return ErrReadFailed.With("detail", err.Error())
	}
	return nil
}
