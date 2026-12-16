#!/usr/bin/env bash
set -euo pipefail

if [[ $EUID -ne 0 ]]; then
  echo "请使用 root 权限运行: curl -fsSL https://raw.githubusercontent.com/yooer/iptv/main/deploy/install.sh | sudo bash"
  exit 1
fi

INSTALL_DIR="/home/ZhuoQu/IPTV"
SERVICE="iptv-server"
REPO_URL="https://github.com/yooer/iptv.git"
REPO_MIRROR="https://gh.tool.do/yooer/iptv.git"
RAW_BASE="https://raw.githubusercontent.com/yooer/iptv/main/deploy"
RAW_MIRROR="https://raw.gh.tool.do/yooer/iptv/main/deploy"
GO_VER="1.26.2"

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) GOARCH="amd64" ;;
  aarch64|arm64) GOARCH="arm64" ;;
  *)
    echo "不支持的架构: $ARCH"
    exit 1
    ;;
esac

RELEASE_URL="https://github.com/yooer/iptv/releases/latest/download/server-linux-${GOARCH}"
RELEASE_MIRROR="https://gh.tool.do/yooer/iptv/releases/latest/download/server-linux-${GOARCH}"

echo "==> 安装基础依赖 (ffmpeg, curl, git, ca-certificates)..."
apt-get update -qq
apt-get install -y -qq ffmpeg curl git ca-certificates tar

mkdir -p "$INSTALL_DIR/data" "$INSTALL_DIR/cache" "$INSTALL_DIR/ffmpeg"

fetch_file() {
  local name="$1" dst="$2"
  curl -fsSL --connect-timeout 10 "$RAW_BASE/$name" -o "$dst" 2>/dev/null || \
    curl -fsSL --connect-timeout 10 "$RAW_MIRROR/$name" -o "$dst"
}

ensure_go() {
  if command -v go >/dev/null 2>&1; then
    local cur
    cur="$(go version | awk '{print $3}' | sed 's/go//')"
    if [[ "$(printf '%s\n' "1.26" "$cur" | sort -V | head -n1)" == "1.26" ]]; then
      return 0
    fi
  fi
  echo "==> 安装 Go ${GO_VER} (${GOARCH})..."
  local tgz="/tmp/go${GO_VER}.linux-${GOARCH}.tar.gz"
  curl -fsSL "https://go.dev/dl/go${GO_VER}.linux-${GOARCH}.tar.gz" -o "$tgz" 2>/dev/null || \
    curl -fsSL "https://golang.google.cn/dl/go${GO_VER}.linux-${GOARCH}.tar.gz" -o "$tgz"
  rm -rf /usr/local/go
  tar -C /usr/local -xzf "$tgz"
  rm -f "$tgz"
  export PATH="/usr/local/go/bin:$PATH"
}

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "==> 下载预编译二进制 (${GOARCH})..."
if curl -fsSL --connect-timeout 15 "$RELEASE_URL" -o "$TMP_DIR/server" 2>/dev/null || \
   curl -fsSL --connect-timeout 15 "$RELEASE_MIRROR" -o "$TMP_DIR/server" 2>/dev/null; then
  echo "    已下载预编译版本"
else
  echo "==> 从 GitHub 拉取源码并编译..."
  ensure_go
  if ! git clone --depth 1 "$REPO_URL" "$TMP_DIR/src" 2>/dev/null; then
    git clone --depth 1 "$REPO_MIRROR" "$TMP_DIR/src"
  fi
  (cd "$TMP_DIR/src" && CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" go build -trimpath -ldflags="-s -w" -o "$TMP_DIR/server" ./cmd/iptv-server)
fi

install -m 0755 "$TMP_DIR/server" "$INSTALL_DIR/server"

echo "==> 安装 iptvctl 与 systemd 服务..."
if [[ -f "$TMP_DIR/src/deploy/iptvctl" ]]; then
  install -m 0755 "$TMP_DIR/src/deploy/iptvctl" /usr/local/bin/iptvctl
  cp "$TMP_DIR/src/deploy/iptv-server.service" "/etc/systemd/system/${SERVICE}.service"
else
  fetch_file "iptvctl" /usr/local/bin/iptvctl
  chmod +x /usr/local/bin/iptvctl
  fetch_file "iptv-server.service" "/etc/systemd/system/${SERVICE}.service"
fi

systemctl daemon-reload
systemctl enable --now "$SERVICE"

echo ""
echo "=================================================="
echo "  IPTV 调度服务安装成功！"
echo "=================================================="
echo "  程序路径:        $INSTALL_DIR/server"
echo "  SQLite 配置库:   $INSTALL_DIR/data/iptv.db"
echo "  缓存与数据目录:  $INSTALL_DIR/cache"
echo "  ffmpeg 组件目录: $INSTALL_DIR/ffmpeg"
echo "  Web 管理界面:    http://<服务器IP>:8080"
echo "  流媒体端口:      5678"
echo ""
echo "  常用管理命令:"
echo "    iptvctl status    # 查看状态"
echo "    iptvctl start     # 启动服务"
echo "    iptvctl stop      # 停止服务"
echo "    iptvctl restart   # 重启服务"
echo "    iptvctl upgrade   # 在线升级"
echo "    iptvctl logs      # 查看实时日志"
echo "=================================================="
