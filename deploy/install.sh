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

pick_cf_ip() {
  if [[ -n "${CF_IP:-}" ]]; then
    return 0
  fi
  echo "==> 自动测速优选 Cloudflare IP..."
  local tmp_res
  tmp_res="$(mktemp)"
  local prefixes=(
    104.16.132 104.17.148 104.18.25 104.19.120 104.20.88 104.21.45 104.22.10 104.24.12 104.25.60 104.26.8
    172.64.80 172.65.12 172.66.40 172.67.150 162.159.128 162.159.135 188.114.96 188.114.97 141.101.90 108.162.198
  )
  for pfx in "${prefixes[@]}"; do
    local ip="${pfx}.$((RANDOM % 200 + 2))"
    (
      local out code t
      out="$(curl -s -o /dev/null --connect-timeout 2 --max-time 3 \
        --resolve "raw.gh.tool.do:443:${ip}" \
        -w "%{http_code} %{time_total}" \
        "https://raw.gh.tool.do/yooer/iptv/main/deploy/iptv-server.service" 2>/dev/null || true)"
      code="${out%% *}"
      t="${out##* }"
      if [[ "$code" == "200" ]]; then
        echo "${t} ${ip}" >> "$tmp_res"
      fi
    ) &
  done
  wait
  if [[ -s "$tmp_res" ]]; then
    CF_IP="$(sort -n "$tmp_res" | head -n1 | awk '{print $2}')"
    local best_t
    best_t="$(sort -n "$tmp_res" | head -n1 | awk '{print $1}')"
    echo "    已选定最优 CF IP: $CF_IP (响应 ${best_t}s)"
  else
    echo "    未检测到可用 CF 节点，使用默认 DNS 解析"
  fi
  rm -f "$tmp_res"
}

download_fast() {
  local dst="$1"
  shift
  local -a resolve_args=()
  if [[ -n "${CF_IP:-}" ]]; then
    resolve_args=(--resolve "gh.tool.do:443:${CF_IP}" --resolve "raw.gh.tool.do:443:${CF_IP}")
  fi
  for url in "$@"; do
    echo "    -> 请求: $url"
    if curl -fL --progress-bar --connect-timeout 4 --speed-limit 51200 --speed-time 5 "${resolve_args[@]}" "$url" -o "$dst"; then
      return 0
    fi
    echo "    -> 下载失败或过慢，切换备用地址..."
    rm -f "$dst"
  done
  return 1
}

echo "==> 安装基础依赖 (ffmpeg, curl, git, ca-certificates)..."
apt-get update -qq
apt-get install -y -qq ffmpeg curl git ca-certificates tar

mkdir -p "$INSTALL_DIR/data" "$INSTALL_DIR/cache" "$INSTALL_DIR/ffmpeg"
pick_cf_ip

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
  download_fast "$tgz" \
    "https://golang.google.cn/dl/go${GO_VER}.linux-${GOARCH}.tar.gz" \
    "https://go.dev/dl/go${GO_VER}.linux-${GOARCH}.tar.gz"
  rm -rf /usr/local/go
  tar -C /usr/local -xzf "$tgz"
  rm -f "$tgz"
  export PATH="/usr/local/go/bin:$PATH"
}

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "==> 下载预编译二进制 (${GOARCH})..."
if download_fast "$TMP_DIR/server" "$RELEASE_MIRROR" "$RELEASE_URL"; then
  echo "    已下载预编译版本"
else
  echo "==> 预编译版本不可用，从 GitHub 镜像拉取源码并编译..."
  ensure_go
  echo "    -> 克隆: $REPO_MIRROR"
  if ! git clone --depth 1 "$REPO_MIRROR" "$TMP_DIR/src" 2>/dev/null; then
    echo "    -> 克隆: $REPO_URL"
    git clone --depth 1 "$REPO_URL" "$TMP_DIR/src"
  fi
  (cd "$TMP_DIR/src" && CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" go build -trimpath -ldflags="-s -w" -o "$TMP_DIR/server" ./cmd/iptv-server)
fi

install -m 0755 "$TMP_DIR/server" "$INSTALL_DIR/server"

echo "==> 安装 iptvctl 与 systemd 服务..."
if [[ -f "$TMP_DIR/src/deploy/iptvctl" ]]; then
  install -m 0755 "$TMP_DIR/src/deploy/iptvctl" /usr/local/bin/iptvctl
  cp "$TMP_DIR/src/deploy/iptv-server.service" "/etc/systemd/system/${SERVICE}.service"
else
  download_fast /usr/local/bin/iptvctl "$RAW_MIRROR/iptvctl" "$RAW_BASE/iptvctl"
  chmod +x /usr/local/bin/iptvctl
  download_fast "/etc/systemd/system/${SERVICE}.service" "$RAW_MIRROR/iptv-server.service" "$RAW_BASE/iptv-server.service"
fi

systemctl daemon-reload
systemctl enable --now "$SERVICE"
sleep 1

echo ""
echo "=================================================="
echo "  IPTV 调度服务安装成功！"
echo "=================================================="
echo "  程序路径:        $INSTALL_DIR/server"
echo "  SQLite 配置库:   $INSTALL_DIR/data/iptv.db"
echo "  缓存与数据目录:  $INSTALL_DIR/cache"
echo "  ffmpeg 组件目录: $INSTALL_DIR/ffmpeg"
echo "  HTTPS 证书目录:  $INSTALL_DIR/data/tls (自签名)"
echo "  Web 管理界面:    https://<服务器IP>"
echo "  流媒体端口:      5678"
if [[ -f "$INSTALL_DIR/data/setup.token" ]]; then
  echo "  安装授权 Token:  $(cat "$INSTALL_DIR/data/setup.token")"
fi
echo ""
echo "  常用管理命令:"
echo "    iptvctl status    # 查看状态"
echo "    iptvctl token     # 查看安装授权 Token"
echo "    iptvctl start     # 启动服务"
echo "    iptvctl stop      # 停止服务"
echo "    iptvctl restart   # 重启服务"
echo "    iptvctl upgrade   # 在线升级"
echo "    iptvctl logs      # 查看实时日志"
echo "=================================================="
