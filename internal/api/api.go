// Package api 是 IPTV 模块的管理接口（基座转发 /api/m/iptv/... 到这里）。
//
// 控制器只做四件事：用 modkit.Bind 解析并验证请求体 → 调用 service 的业务方法 → 写操作日志 → 返回结果。
// 不直接读写配置，不在这里写校验逻辑。接口约定见 docs/api.md。
package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"iptv/internal/conf"
	"iptv/internal/ffinst"
	"iptv/internal/logos"
	"iptv/internal/service"
	"iptv/internal/video"
	"iptv/pkg/apierr"
	"iptv/pkg/version"
	"iptv/pkg/modkit"
)

type handler struct{ s *service.Service }

// 权限。
const (
	anyRole = iota // 任何已登录角色（含前台）
	staff          // 管理员、工程
)

// route 是一条接口：pattern 为 "方法 路径"。
type route struct {
	pattern string
	perm    int
	h       http.HandlerFunc
}

// routes 是模块的全部接口。docs/api.md 必须逐条登记（见 TestAPIDoc）。
func (h *handler) routes() []route {
	return []route{
		{"GET /info", anyRole, h.info},
		{"GET /status", anyRole, h.status},

		// 频道
		{"GET /channels", staff, h.channels},
		{"POST /channels", staff, h.addChannel},
		{"PUT /channels/{id}", staff, h.updateChannel},
		{"POST /channels/delete", staff, h.deleteChannels},
		{"POST /channels/batch", staff, h.batch},
		{"POST /channels/start", staff, h.control("start")},
		{"POST /channels/stop", staff, h.control("stop")},
		{"POST /channels/restart", staff, h.control("restart")},
		{"GET /channels/text", staff, h.channelsText},
		{"PUT /channels/text", staff, h.setChannelsText},
		{"POST /channels/import/preview", staff, h.importPreview},
		{"POST /channels/import", staff, h.importChannels},
		{"GET /channels/{id}/logo", anyRole, h.logo},
		{"PUT /channels/{id}/logo", staff, h.setLogo},
		{"DELETE /channels/{id}/logo", staff, h.deleteLogo},
		{"PUT /channels/{id}/logo-key", staff, h.setLogoKey},

		// 播放器：固定地址 198.19.255.254 的状态、开机画面
		{"GET /player", staff, h.player},
		{"GET /player/splash", staff, h.splash},
		{"POST /player/splash", staff, h.setSplash},
		{"DELETE /player/splash", staff, h.deleteSplash},

		// 台标库（用户选的来源：台标地址模板、台标包）
		{"GET /logos", staff, h.logoLib},
		{"PUT /logos/source", staff, h.setLogoSource},
		{"POST /logos/pack", staff, h.downloadLogoPack},
		{"POST /logos/pack/upload", staff, h.uploadLogoPack},
		{"POST /logos/refresh", staff, h.refreshLogos},
		{"PUT /logos/cloud", staff, h.setLogoCloud},
		{"POST /logos/cloud/refresh", staff, h.refreshLogoCloud},
		{"POST /logos/cf/refresh", staff, h.refreshCF},
		{"GET /logos/search", staff, h.searchLogos},
		{"GET /logos/image", staff, h.logoLibImage},
		{"GET /channels/{id}/thumb", anyRole, h.thumb},
		{"POST /channels/thumbs/refresh", anyRole, h.refreshThumbs},
		{"GET /channels/{id}/preview/{file}", anyRole, h.preview},
		{"GET /presets", staff, h.presets},

		// 软件转码组件（用户安装的带 libx264 的完整版 ffmpeg）
		{"GET /ffmpeg", staff, h.ffStatus},
		{"POST /ffmpeg/install", staff, h.ffInstall},
		{"POST /ffmpeg/upload", staff, h.ffUpload},
		{"DELETE /ffmpeg", staff, h.ffRemove},

		// 视频文件（video:// 源：网关上的视频循环播放成频道）
		{"GET /videos", staff, h.videos},
		{"POST /videos", staff, h.uploadVideo},
		{"PUT /videos/{id}", staff, h.renameVideo},
		{"DELETE /videos/{id}", staff, h.deleteVideo},

		// 组播扫描
		{"POST /scan", staff, h.startScan},
		{"GET /scan", staff, h.scanStatus},
		{"DELETE /scan", staff, h.stopScan},
		{"PUT /channels/order", staff, h.orderChannels},
		{"GET /channels/{id}/history", anyRole, h.channelHistory},
		{"GET /channels/{id}/events", anyRole, h.channelEvents},
		{"GET /channels/{id}/viewers", staff, h.channelViewers},
		{"GET /boxes", staff, h.boxes},
		{"PUT /boxes/{id}", staff, h.setBoxNote},
		{"POST /boxes/delete", staff, h.deleteBoxes},
		{"POST /channels/{id}/diagnose", staff, h.diagnose},
		{"GET /history", anyRole, h.history},

		// 分组
		{"GET /groups", staff, h.groups},
		{"POST /groups", staff, h.addGroup},
		{"PUT /groups/order", staff, h.orderGroups},
		{"POST /groups/rename", staff, h.renameGroup},
		{"POST /groups/delete", staff, h.deleteGroup},

		// 节目单
		{"GET /epg", staff, h.epgView},
		{"PUT /epg/settings", staff, h.setEPGSettings},
		{"POST /epg/sources", staff, h.addEPGSource},
		{"PUT /epg/sources/{id}", staff, h.updateEPGSource},
		{"POST /epg/sources/delete", staff, h.deleteEPGSources},
		{"PUT /epg/sources/order", staff, h.orderEPGSources},
		{"POST /epg/refresh", staff, h.refreshEPG},
		{"GET /epg/search", staff, h.searchEPG},
		{"PUT /channels/{id}/epg", staff, h.setChannelEPG},

		// 组播上联
		{"GET /uplinks", staff, h.uplinks},
		{"POST /uplinks", staff, h.addUplink},
		{"PUT /uplinks/{id}", staff, h.updateUplink},
		{"DELETE /uplinks/{id}", staff, h.deleteUplink},

		// 服务设置
		{"GET /settings", staff, h.settings},
		{"GET /ifaces", staff, h.ifaces},
		{"PUT /settings", staff, h.setSettings},

		// 回放（录到哪里、空间、各频道的录制情况；设置在 PUT /settings）
		{"GET /replay", staff, h.replay},
		{"POST /replay/clear", staff, h.clearReplay},
	}
}

// Handler 返回模块接口。
func Handler(s *service.Service) http.Handler {
	h := &handler{s: s}
	mux := http.NewServeMux()
	for _, rt := range h.routes() {
		f := rt.h
		if rt.perm == staff {
			f = modkit.Require(f, "admin", "engineer")
		} else {
			f = modkit.Require(f, "admin", "engineer", "frontdesk")
		}
		mux.HandleFunc(rt.pattern, f)
	}
	for _, rt := range h.localRoutes() {
		mux.HandleFunc(rt.pattern, modkit.RequireLocal(rt.h))
	}
	return mux
}

// localRoutes 是给网关本机其他模块调用的接口（modkit.RequireLocal：只认 zq-<模块名> 程序直接调用，带登录用户的请求也拒绝；
// 基座不把浏览器请求转到 /local/）。docs/api.md 写作 `GET iptv:/local/channels`（见 TestAPIDoc）。
func (h *handler) localRoutes() []route {
	return []route{
		{"GET /local/channels", staff, h.localChannels}, // 智慧桌面后台的频道下拉（IPTV 1.3.3）
		{"GET /local/epg", staff, h.localEPG},           // 智慧桌面：一个频道的节目表（IPTV 1.4.0）
		{"GET /local/epg/now", staff, h.localEPGNow},    // 智慧桌面：各频道正在播 / 下一个（IPTV 1.4.0）
	}
}

// localChannels 给本机其他模块（智慧桌面）读频道列表和当前输出端口。
func (h *handler) localChannels(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.LocalChannelsInfo())
}

// localEPG 给本机其他模块（智慧桌面）按频道取节目表（Unix 秒）。
func (h *handler) localEPG(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	q := conf.LocalEPGQuery{Channel: v.Get("channel"), From: v.Get("from"), To: v.Get("to")}
	if err := q.Validate(); err != nil {
		fail(w, err)
		return
	}
	out, err := h.s.LocalEPGFor(q)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.JSON(w, http.StatusOK, out)
}

// localEPGNow 给本机其他模块（智慧桌面）各频道正在播和下一个节目。
func (h *handler) localEPGNow(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.LocalEPGNow())
}

// ---------- 响应 ----------

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrNotFound), errors.Is(err, video.ErrNotFound), errors.Is(err, logos.ErrNotFound):
		modkit.Fail(w, http.StatusNotFound, err)
	case apierr.From(err) != nil:
		modkit.Fail(w, http.StatusBadRequest, err)
	default:
		modkit.Fail(w, http.StatusInternalServerError, err)
	}
}

func result(w http.ResponseWriter, v any, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	modkit.JSON(w, http.StatusOK, v)
}

func done(w http.ResponseWriter, r *http.Request, err error, action, detail string) {
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, action, detail)
	modkit.OK(w)
}

// pathID 取路径参数并检查格式，不合格时已返回 404。
func pathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !conf.ValidID(id) {
		fail(w, service.ErrNotFound)
		return "", false
	}
	return id, true
}

// ---------- 模块信息与状态 ----------

func (h *handler) info(w http.ResponseWriter, r *http.Request) {
	id := modkit.From(r)
	set := h.s.Settings()
	modkit.JSON(w, http.StatusOK, map[string]any{"module": "iptv", "version": version.Version, "user": id.User, "role": id.Role,
		"port": set.Port, "idle_stop": set.IdleStop, "license": h.s.License(), "ffmpeg": h.s.FFmpegCaps()})
}

func (h *handler) status(w http.ResponseWriter, r *http.Request) {
	focus := service.ParseFocus(r.URL.Query().Get("focus"))
	sum := h.s.Status(focus)
	if modkit.From(r).Role == "frontdesk" {
		sum = service.ForFrontdesk(sum) // 前台只看状态，不返回源地址等配置
	}
	modkit.JSON(w, http.StatusOK, sum)
}

// ---------- 频道 ----------

func (h *handler) channels(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.Channels())
}

func (h *handler) addChannel(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.ChannelInput](w, r)
	if !ok {
		return
	}
	id, err := h.s.AddChannel(*in)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.channel.add", in.Name)
	modkit.JSON(w, http.StatusOK, map[string]string{"id": id})
}

func (h *handler) updateChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	in, ok := modkit.Bind[conf.ChannelInput](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.UpdateChannel(id, *in), "iptv.channel.update", in.Name)
}

func (h *handler) deleteChannels(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[modkit.IDs](w, r)
	if !ok {
		return
	}
	names, err := h.s.DeleteChannels(in.IDs)
	done(w, r, err, "iptv.channel.delete", strings.Join(names, ","))
}

func (h *handler) batch(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.BatchInput](w, r)
	if !ok {
		return
	}
	res, err := h.s.Batch(*in)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.channel.batch", service.BatchDesc(*in, res.Changed))
	modkit.JSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
		service.BatchResult
	}{true, res})
}

func (h *handler) control(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		in, ok := modkit.Bind[modkit.IDs](w, r)
		if !ok {
			return
		}
		err := h.s.Control(in.IDs, action)
		done(w, r, err, "iptv.channel."+action, h.s.ChannelNames(in.IDs))
	}
}

func (h *handler) channelsText(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, map[string]string{"text": h.s.ChannelsText()})
}

func (h *handler) setChannelsText(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.TextInput](w, r)
	if !ok {
		return
	}
	res, err := h.s.SetChannelsText(in.Text)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.channel.text", fmt.Sprintf("+%d ~%d -%d", res.Added, res.Updated, res.Deleted))
	modkit.JSON(w, http.StatusOK, map[string]any{"ok": true, "added": res.Added, "updated": res.Updated, "deleted": res.Deleted})
}

func (h *handler) importPreview(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.ImportInput](w, r)
	if !ok {
		return
	}
	p, err := h.s.PreviewImport(r.Context(), *in)
	result(w, p, err)
}

func (h *handler) importChannels(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.ImportInput](w, r)
	if !ok {
		return
	}
	p, err := h.s.Import(r.Context(), *in)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.channel.import", fmt.Sprintf("+%d", p.New))
	modkit.JSON(w, http.StatusOK, p)
}

func (h *handler) setLogo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	in, ok := modkit.Bind[conf.LogoInput](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.SetLogo(id, in.Image()), "iptv.logo.update", h.s.ChannelNames([]string{id}))
}

func (h *handler) deleteLogo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	name := h.s.ChannelNames([]string{id})
	done(w, r, h.s.DeleteLogo(id), "iptv.logo.delete", name)
}

func (h *handler) thumb(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	img := h.s.Thumb(id)
	if img == nil {
		fail(w, service.ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(img)
}

func (h *handler) logo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	img := h.s.Logo(id)
	if img == nil {
		fail(w, service.ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(img))
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(img)
}

// refreshThumbs 马上重新截指定频道的缩略图（运行状态页的“刷新缩略图”）。
func (h *handler) refreshThumbs(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[modkit.IDs](w, r)
	if !ok {
		return
	}
	n := h.s.RefreshThumbs(in.IDs)
	modkit.Audit(r, "iptv.thumb.refresh", fmt.Sprintf("%d", n))
	modkit.JSON(w, http.StatusOK, map[string]any{"ok": true, "count": n})
}

// preview 是管理页面预览播放用的流（音频转成 AAC），经基座转发，需要登录：
// live.ts 是连续的 HTTP-TS（页面用 MSE 直接播，起播快），index.m3u8 和 <序号>.ts 是 HLS（不支持 MSE 的浏览器用）。
func (h *handler) preview(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	file := r.PathValue("file")
	if file == "live.ts" {
		h.previewLive(w, r, id)
		return
	}
	if file == "index.m3u8" {
		pl, err := h.s.PreviewPlaylist(r.Context(), id, func(seq uint64) string { return strconv.FormatUint(seq, 10) + ".ts" })
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte(pl))
		return
	}
	n, isTS := strings.CutSuffix(file, ".ts")
	seq, err := strconv.ParseUint(n, 10, 64)
	if !isTS || err != nil {
		fail(w, service.ErrNotFound)
		return
	}
	data := h.s.PreviewSegment(id, seq)
	if data == nil {
		fail(w, service.ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "max-age=60")
	w.Write(data)
}

// previewLive 写出预览的连续 HTTP-TS，直到页面断开或预览停止。每块马上写出并刷新（同时预览的数量有上限，不用攒批）。
func (h *handler) previewLive(w http.ResponseWriter, r *http.Request, id string) {
	v, leave, err := h.s.WatchPreview(id)
	if err != nil {
		fail(w, err)
		return
	}
	defer leave()
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	rc.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case b, ok := <-v.C:
			if !ok {
				return
			}
			if _, err := w.Write(b); err != nil {
				return
			}
			rc.Flush()
		}
	}
}

func (h *handler) presets(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, conf.Presets)
}

// ---------- 节目单 ----------

func (h *handler) epgView(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.EPG())
}

func (h *handler) setEPGSettings(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.EPGSettings](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.SetEPGSettings(*in), "iptv.epg.settings", "")
}

func (h *handler) addEPGSource(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.EPGSourceInput](w, r)
	if !ok {
		return
	}
	id, err := h.s.AddEPGSource(*in)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.epg.add", in.URL)
	modkit.JSON(w, http.StatusOK, map[string]string{"id": id})
}

func (h *handler) updateEPGSource(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	in, ok := modkit.Bind[conf.EPGSourceInput](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.UpdateEPGSource(id, *in), "iptv.epg.update", in.URL)
}

func (h *handler) deleteEPGSources(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[modkit.IDs](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.DeleteEPGSources(in.IDs), "iptv.epg.delete", strings.Join(in.IDs, ","))
}

func (h *handler) refreshEPG(w http.ResponseWriter, r *http.Request) {
	h.s.RefreshEPG()
	modkit.OK(w)
}

func (h *handler) searchEPG(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if len(q) > 64 {
		q = q[:64]
	}
	modkit.JSON(w, http.StatusOK, h.s.SearchEPG(q))
}

func (h *handler) setChannelEPG(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	in, ok := modkit.Bind[conf.EPGMapInput](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.SetChannelEPG(id, in.EPGID), "iptv.epg.map", h.s.ChannelNames([]string{id})+" "+in.EPGID)
}

// ---------- 组播上联 ----------

func (h *handler) uplinks(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.Uplinks())
}

func (h *handler) addUplink(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.UplinkInput](w, r)
	if !ok {
		return
	}
	id, err := h.s.AddUplink(*in)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.uplink.add", in.Port)
	modkit.JSON(w, http.StatusOK, map[string]string{"id": id})
}

func (h *handler) updateUplink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	in, ok := modkit.Bind[conf.UplinkInput](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.UpdateUplink(id, *in), "iptv.uplink.update", id)
}

func (h *handler) deleteUplink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	done(w, r, h.s.DeleteUplink(id), "iptv.uplink.delete", id)
}

// ---------- 服务设置 ----------

func (h *handler) replay(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.ReplayInfo())
}

func (h *handler) clearReplay(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[modkit.IDs](w, r)
	if !ok {
		return
	}
	names, err := h.s.ClearReplay(in.IDs)
	done(w, r, err, "iptv.replay.clear", strings.Join(names, ","))
}

func (h *handler) settings(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.Settings())
}

func (h *handler) ifaces(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.Ifaces())
}

func (h *handler) setSettings(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.Settings](w, r)
	if !ok {
		return
	}
	old := h.s.Settings()
	detail := ""
	switch { // 旁路模式开关、来源网段写进操作日志
	case in.Bypass && (!old.Bypass || strings.Join(in.BypassNets, ",") != strings.Join(old.BypassNets, ",")):
		detail = "bypass on " + strings.Join(in.BypassNets, ",")
	case !in.Bypass && old.Bypass:
		detail = "bypass off"
	}
	if strings.Join(in.AllowNets, ",") != strings.Join(old.AllowNets, ",") || in.ReturnGW != old.ReturnGW { // IPTV 服务器模式
		detail = strings.TrimSpace(detail + " allow " + strings.Join(in.AllowNets, ",") + " gw " + in.ReturnGW)
	}
	done(w, r, h.s.SetSettings(*in), "iptv.settings.update", detail)
}

// ---------- 分组和频道顺序 ----------

func (h *handler) groups(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.Groups())
}

func (h *handler) addGroup(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.GroupInput](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.AddGroup(in.Name), "iptv.group.add", in.Name)
}

func (h *handler) renameGroup(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.GroupRename](w, r)
	if !ok {
		return
	}
	n, err := h.s.RenameGroup(in.From, in.To)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.group.rename", fmt.Sprintf("%s → %s（%d 个频道）", in.From, in.To, n))
	modkit.JSON(w, http.StatusOK, map[string]any{"ok": true, "channels": n})
}

func (h *handler) deleteGroup(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.GroupInput](w, r)
	if !ok {
		return
	}
	n, err := h.s.DeleteGroup(in.Name)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.group.delete", fmt.Sprintf("%s（%d 个频道改为未分组）", in.Name, n))
	modkit.JSON(w, http.StatusOK, map[string]any{"ok": true, "channels": n})
}

func (h *handler) orderGroups(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.GroupOrder](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.OrderGroups(in.Names), "iptv.group.order", strings.Join(in.Names, "、"))
}

func (h *handler) orderChannels(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.ChannelOrder](w, r)
	if !ok {
		return
	}
	n, err := h.s.OrderChannels(in.IDs)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.channel.order", fmt.Sprintf("%d 个频道的频道号变了", n))
	modkit.JSON(w, http.StatusOK, map[string]any{"ok": true, "changed": n})
}

// ---------- 运行历史、事件、诊断 ----------

// histRange 解析 ?range=1h|6h|24h（默认 1h）。
func histRange(r *http.Request) time.Duration {
	switch r.URL.Query().Get("range") {
	case "6h":
		return 6 * time.Hour
	case "24h":
		return 24 * time.Hour
	}
	return time.Hour
}

func (h *handler) history(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, map[string]any{"interval": int(service.HistoryEvery.Seconds()), "points": h.s.History(histRange(r))})
}

func (h *handler) channelHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := h.s.ChannelHistory(id, histRange(r))
	result(w, map[string]any{"interval": int(service.HistoryEvery.Seconds()), "points": p}, err)
}

func (h *handler) channelEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ev, err := h.s.Events(id)
	if modkit.From(r).Role == "frontdesk" {
		ev = service.EventsForFrontdesk(ev) // 错误详情里可能带节目源地址（含鉴权参数）
	}
	result(w, ev, err)
}

func (h *handler) diagnose(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	res, err := h.s.Diagnose(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.channel.diagnose", res.Name)
	modkit.JSON(w, http.StatusOK, res)
}

// ffStatus 返回软件转码组件的情况：内置 ffmpeg 的能力、已安装的完整版、安装进度、默认来源。
func (h *handler) ffStatus(w http.ResponseWriter, r *http.Request) {
	meta, job := h.s.FF.Status()
	modkit.JSON(w, http.StatusOK, map[string]any{
		"caps": h.s.FFmpegCaps(), "installed": meta, "job": job,
		"default": map[string]string{"url": ffinst.DefaultURL, "sha256": ffinst.DefaultSHA256, "name": ffinst.DefaultName},
	})
}

// ffInstall 后台从地址下载安装；地址为空时用默认来源（核对它固定的 SHA-256）。
func (h *handler) ffInstall(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.FFInstallInput](w, r)
	if !ok {
		return
	}
	u, sha := in.URL, in.SHA256
	if u == "" {
		u, sha = ffinst.DefaultURL, ffinst.DefaultSHA256
	}
	done(w, r, h.s.FF.InstallURL(u, sha), "iptv.ffmpeg.install", u)
}

// ffUpload 安装上传的文件（请求体就是文件；?name= 文件名，?sha256= 可选）。
func (h *handler) ffUpload(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	in := conf.FFInstallInput{URL: "", SHA256: r.URL.Query().Get("sha256")}
	if err := in.Validate(); err != nil {
		fail(w, err)
		return
	}
	body := http.MaxBytesReader(w, r.Body, ffinst.MaxDownload+1)
	done(w, r, h.s.FF.InstallReader(r.Context(), body, name, in.SHA256), "iptv.ffmpeg.install", "upload:"+name)
}

func (h *handler) ffRemove(w http.ResponseWriter, r *http.Request) {
	done(w, r, h.s.FF.Remove(), "iptv.ffmpeg.remove", "")
}

func (h *handler) videos(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.VideoList())
}

// uploadVideo 保存上传的视频文件（请求体就是文件；?name= 名称，一般是文件名）。MP4 会转成 TS，大文件要等一会儿。
func (h *handler) uploadVideo(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if _, err := video.CleanName(name); err != nil {
		fail(w, err)
		return
	}
	body := http.MaxBytesReader(w, r.Body, video.MaxSize+1)
	v, err := h.s.AddVideo(body, name)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.video.add", v.Name)
	modkit.JSON(w, http.StatusOK, v)
}

func (h *handler) renameVideo(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.VideoNameInput](w, r)
	if !ok {
		return
	}
	v, err := h.s.RenameVideo(r.PathValue("id"), in.Name)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.video.rename", v.Name)
	modkit.JSON(w, http.StatusOK, v)
}

func (h *handler) deleteVideo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	done(w, r, h.s.DeleteVideo(id), "iptv.video.delete", id)
}

// channelViewers 返回正在看频道的终端（只给管理员和工程：房间终端的地址不给前台看）。
func (h *handler) channelViewers(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := h.s.Viewers(r.Context(), id)
	result(w, v, err)
}

// boxes 返回电视盒子列表（只给管理员和工程：房间终端的地址不给前台看）。
func (h *handler) boxes(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.Boxes(r.Context()))
}

func (h *handler) setBoxNote(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	in, ok := modkit.Bind[conf.BoxNoteInput](w, r)
	if !ok {
		return
	}
	b, err := h.s.SetBoxNote(id, in.Note)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.box.note", b.IP+" "+in.Note)
	modkit.JSON(w, http.StatusOK, b)
}

func (h *handler) deleteBoxes(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[modkit.IDs](w, r)
	if !ok {
		return
	}
	names, err := h.s.DeleteBoxes(in.IDs)
	done(w, r, err, "iptv.box.delete", strings.Join(names, ","))
}

func (h *handler) player(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, map[string]any{"vip": h.s.VIP(), "bypass": h.s.Bypass(), "server": h.s.ServerInfo(), "splash": h.s.SplashInfo(), "apk": h.s.PlayerApkInfo()})
}

// splash 返回开机画面（页面预览）。
func (h *handler) splash(w http.ResponseWriter, r *http.Request) {
	b := h.s.Splash()
	if b == nil {
		fail(w, service.ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(b))
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}

// setSplash 上传开机画面：请求体是图片本身（PNG / JPEG / GIF / WebP，8 MB 以内；比 JSON 的 base64 上限大，所以不走 Bind）。
func (h *handler) setSplash(w http.ResponseWriter, r *http.Request) {
	done(w, r, h.s.SetSplash(http.MaxBytesReader(w, r.Body, service.MaxSplash+1)), "iptv.splash.update", "")
}

func (h *handler) deleteSplash(w http.ResponseWriter, r *http.Request) {
	done(w, r, h.s.DeleteSplash(), "iptv.splash.delete", "")
}

func (h *handler) logoLib(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.LogoLibStatus())
}

func (h *handler) setLogoSource(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.LogoSourceInput](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.SetLogoSource(*in), "iptv.logos.source", in.Mode+" "+in.Template)
}

func (h *handler) downloadLogoPack(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.LogoPackInput](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.StartLogoPack(in.URL), "iptv.logos.pack", in.URL)
}

// uploadLogoPack 安装上传的台标包（请求体就是 zip / tar.gz；?name= 文件名），在请求里同步完成。
func (h *handler) uploadLogoPack(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	n, err := h.s.InstallLogoPack(http.MaxBytesReader(w, r.Body, logos.MaxPack+1), name)
	if err != nil {
		fail(w, err)
		return
	}
	modkit.Audit(r, "iptv.logos.pack", "upload:"+name)
	modkit.JSON(w, http.StatusOK, map[string]any{"count": n})
}

// setLogoCloud 打开 / 关闭云平台台标包（关闭时删掉已下载的）。
func (h *handler) setLogoCloud(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.LogoCloudInput](w, r)
	if !ok {
		return
	}
	detail := "off"
	if in.On {
		detail = "on"
	}
	done(w, r, h.s.SetLogoCloud(in.On), "iptv.logos.cloud", detail)
}

// refreshLogoCloud 马上检查云平台台标包（后台进行，GET /logos 的 cloud 看结果）。
func (h *handler) refreshLogoCloud(w http.ResponseWriter, r *http.Request) {
	if err := h.s.RefreshLogoCloud(); err != nil {
		fail(w, err)
		return
	}
	modkit.OK(w)
}

func (h *handler) refreshCF(w http.ResponseWriter, r *http.Request) {
	logos.RefreshCFIP(r.Context(), "gh.tool.do")
	modkit.JSON(w, http.StatusOK, logos.GetCFStatus())
}

func (h *handler) refreshLogos(w http.ResponseWriter, r *http.Request) {
	h.s.RefreshLogos()
	modkit.OK(w)
}

func (h *handler) searchLogos(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.SearchLogos(r.URL.Query().Get("q")))
}

func (h *handler) logoLibImage(w http.ResponseWriter, r *http.Request) {
	img := h.s.LogoLibImage(r.URL.Query().Get("key"))
	if img == nil {
		fail(w, logos.ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "max-age=300")
	w.Write(img)
}

func (h *handler) setLogoKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	in, ok := modkit.Bind[conf.LogoKeyInput](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.SetChannelLogoKey(r.Context(), id, in.Key), "iptv.logo.update", h.s.ChannelNames([]string{id})+" "+in.Key)
}

// startScan 开始组播扫描（后台进行，用 GET /scan 看进度和结果）。
func (h *handler) startScan(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[conf.ScanInput](w, r)
	if !ok {
		return
	}
	detail := in.Device + " " + strings.Join(in.Ranges, ",")
	if in.Auto() {
		detail = in.Device + " auto" // 自动找（没有手填地址段）
	}
	done(w, r, h.s.StartScan(*in), "iptv.scan.start", detail)
}

func (h *handler) scanStatus(w http.ResponseWriter, r *http.Request) {
	modkit.JSON(w, http.StatusOK, h.s.ScanStatus())
}

func (h *handler) stopScan(w http.ResponseWriter, r *http.Request) {
	h.s.StopScan()
	modkit.Audit(r, "iptv.scan.stop", "")
	modkit.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *handler) orderEPGSources(w http.ResponseWriter, r *http.Request) {
	in, ok := modkit.Bind[modkit.IDs](w, r)
	if !ok {
		return
	}
	done(w, r, h.s.OrderEPGSources(in.IDs), "iptv.epg.order", strings.Join(in.IDs, ","))
}
