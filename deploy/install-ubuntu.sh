#!/usr/bin/env bash
set -euo pipefail

if [[ $EUID -ne 0 ]]; then
  echo "请使用 root 权限运行: sudo bash $0"
  exit 1
fi

INSTALL_DIR="/home/ZhuoQu/IPTV"
BIN_PATH="${1:-./dist/server}"
if [[ ! -f "$BIN_PATH" ]]; then
  echo "找不到二进制文件: $BIN_PATH"
  echo "请先执行 make build-linux 或传入二进制路径: sudo bash $0 /path/to/server"
  exit 1
fi

echo "==> 安装运行依赖 (ffmpeg)..."
apt-get update -qq
apt-get install -y -qq ffmpeg ca-certificates

echo "==> 创建数据、缓存与 ffmpeg 目录 ($INSTALL_DIR)..."
mkdir -p "$INSTALL_DIR/data" "$INSTALL_DIR/cache" "$INSTALL_DIR/ffmpeg"

echo "==> 安装二进制、iptvctl 与 systemd 服务..."
install -m 0755 "$BIN_PATH" "$INSTALL_DIR/server"
install -m 0755 "$(dirname "$0")/iptvctl" /usr/local/bin/iptvctl
cp "$(dirname "$0")/iptv-server.service" /etc/systemd/system/iptv-server.service

systemctl daemon-reload
systemctl enable --now iptv-server

echo ""
echo "IPTV 服务已安装并启动！"
echo "  - 安装目录: $INSTALL_DIR"
echo "  - SQLite 配置库: $INSTALL_DIR/data/iptv.db"
echo "  - 缓存与数据目录: $INSTALL_DIR/cache"
echo "  - ffmpeg 组件目录: $INSTALL_DIR/ffmpeg"
echo "  - 管理界面: http://<服务器IP>:8080"
echo "  - 播放端口: 5678 (可在管理界面 -> 服务设置中修改)"
echo "  - 查看状态: systemctl status iptv-server"
echo "  - 查看日志: journalctl -u iptv-server -f"
