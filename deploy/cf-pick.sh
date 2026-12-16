#!/usr/bin/env bash
# 自动从 Cloudflare IP 段采样测速，挑选访问 raw.gh.tool.do 延迟最低的可用 IP。
# 用法:
#   CF_IP="$(bash cf-pick.sh)"
set -euo pipefail

HOST="${1:-raw.gh.tool.do}"
TEST_PATH="${2:-/yooer/iptv/main/deploy/iptv-server.service}"

# 优先从 Cloudflare 官方获取 IPv4 段；失败时使用内置常用段
CF_PREFIXES=(
  104.16.132 104.17.148 104.18.25 104.19.120 104.20.88 104.21.45 104.22.10 104.24.12 104.25.60 104.26.8
  172.64.80 172.65.12 172.66.40 172.67.150
  162.159.128 162.159.135
  188.114.96 188.114.97
  141.101.90 108.162.198
)

TMP_RES="$(mktemp)"
trap 'rm -f "$TMP_RES"' EXIT

probe_ip() {
  local ip="$1"
  local out code t
  out="$(curl -s -o /dev/null --connect-timeout 2 --max-time 3 \
    --resolve "${HOST}:443:${ip}" \
    -w "%{http_code} %{time_total}" \
    "https://${HOST}${TEST_PATH}" 2>/dev/null || true)"
  code="${out%% *}"
  t="${out##* }"
  if [[ "$code" == "200" ]]; then
    echo "${t} ${ip}" >> "$TMP_RES"
  fi
}

for pfx in "${CF_PREFIXES[@]}"; do
  ip="${pfx}.$((RANDOM % 200 + 2))"
  probe_ip "$ip" &
done
wait

if [[ -s "$TMP_RES" ]]; then
  sort -n "$TMP_RES" | head -n1 | awk '{print $2}'
fi
