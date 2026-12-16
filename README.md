# IPTV 独立调度服务（Ubuntu Server 版）

面向 Ubuntu / Linux 服务器独立部署的 IPTV 流媒体调度与分发服务，内嵌 Vue 3 管理界面，所有配置持久化到 SQLite，编译为单一静态 Go 二进制文件即可运行。

## 功能概览

- **Web 管理界面**（默认 `:8080`）：频道管理、运行状态、上联线路、EPG 节目单、回放录制、服务设置
- **流媒体输出**（默认 `:5678`）：HTTP-TS (`/live/<id>.ts`)、HLS (`/hls/<id>/index.m3u8`) 及 UDP 广播发现
- **多网卡分工与输出口绑定**：支持在「服务设置 -> 输出设置」中绑定一个或多个 HTTP / 组播输出口，未绑定网卡不对外输出（例如：口 A 负责上网/管理/取流+输出，口 B 专职输出）
- **内置在线台标获取**：直接从 GitHub（`fanmingming/live`）同步台标包，并自动使用 `https://gh.tool.do/...` 作为备用镜像加速下载
- **SQLite 配置存储**：全部服务设置、频道、分组、上联线路、EPG 配置统一存储在 `/home/ZhuoQu/IPTV/data/iptv.db`（WAL 模式 + 事务提交），不使用 `.env` 文件

## 方式一：Ubuntu 一键在线安装（推荐）

在 Ubuntu 服务器上直接执行以下任意一条命令即可完成安装并启动（自动适配直连或 `gh.tool.do` 国内镜像）：

```bash
# GitHub 直连
curl -fsSL https://raw.githubusercontent.com/yooer/iptv/main/deploy/install.sh | sudo bash

# 国内加速镜像
curl -fsSL https://raw.gh.tool.do/yooer/iptv/main/deploy/install.sh | sudo bash
```

安装完成后可直接使用 **`iptvctl`** 管理服务：

```bash
iptvctl status      # 查看运行状态
iptvctl start       # 启动服务
iptvctl stop        # 停止服务
iptvctl restart     # 重启服务
iptvctl logs        # 查看实时日志
iptvctl upgrade     # 在线升级（保留数据库与缓存）
iptvctl uninstall   # 卸载服务
```

## 方式二：手动编译并安装到 Ubuntu

### 1. 构建 Linux 二进制

在开发机（需 Go 1.26+ 与 Node.js 18+）执行：

```bash
cd web && npm install && npm run build && cd ..
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/server ./cmd/iptv-server
```

### 2. 上传并安装到 Ubuntu

将 `dist/server` 和 `deploy/` 目录上传到 Ubuntu 服务器后执行：

```bash
sudo bash deploy/install-ubuntu.sh ./dist/server
```

## 方式二：Docker 部署

```bash
docker build -t iptv-server .
docker run -d --name iptv-server \
  --network host \
  -v /home/ZhuoQu/IPTV:/home/ZhuoQu/IPTV \
  iptv-server
```

> 使用 `--network host` 可直接接收局域网组播流和 UDP 广播发现。

## 启动参数

| 参数 | 默认值 | 说明 |
|---|---|---|
| `-admin` | `:8080` | 管理界面与 API 监听地址 |
| `-db` | `/home/ZhuoQu/IPTV/data/iptv.db` | SQLite 配置数据库路径 |
| `-data` | `/home/ZhuoQu/IPTV/cache` | 缓存与数据目录（视频、台标、EPG、回放录像） |
| `-ffdir` | `/home/ZhuoQu/IPTV/ffmpeg` | ffmpeg 组件目录 |
| `-ffmpeg` | 自动从 `PATH` 查找 | `ffmpeg` 可执行文件路径 |
| `-auth-user` | 空 | 管理后台用户名（与 `-auth-pass` 同为空则免登录） |
| `-auth-pass` | 空 | 管理后台密码 |
| `-logo-repo` | `fanmingming/live` | 内置在线台标 GitHub 仓库 |
| `-logo-branch` | `main` | 内置在线台标 GitHub 分支 |
| `-logo-dir` | `tv` | 内置在线台标目录 |
