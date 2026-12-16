// 前端格式校验（与后端验证器规则一致；后端仍会再校验一次）。
// 单行 IP、IP/掩码位输入必须前后端都校验；多行 IP 列表只由后端校验。

const OCTET = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)$/

// isIPv4 判断点分十进制 IPv4 格式（不允许前导零）。
export function isIPv4(s) {
  const p = String(s ?? '').split('.')
  return p.length === 4 && p.every((x) => OCTET.test(x))
}

const toInt = (s) => String(s).split('.').reduce((n, x) => n * 256 + Number(x), 0)

// isHostIP 判断可用作主机地址的 IPv4：不是 0.0.0.0、组播地址、255.255.255.255。
export function isHostIP(s) {
  if (!isIPv4(s)) return false
  const first = Number(String(s).split('.')[0])
  return s !== '0.0.0.0' && s !== '255.255.255.255' && !(first >= 224 && first <= 239)
}

// maskBits 返回连续子网掩码的位数，不是合法掩码时返回 -1。
export function maskBits(s) {
  if (!isIPv4(s)) return -1
  const n = toInt(s)
  const inv = (~n >>> 0) >>> 0
  if ((inv & (inv + 1)) !== 0) return -1 // 取反后必须是 0…01…1
  return 32 - Math.log2(inv + 1)
}

// isMask 判断子网掩码，位数在 [min, max] 内（内网、外网地址的掩码为 8–30）。
export function isMask(s, min = 0, max = 32) {
  const b = maskBits(s)
  return b >= min && b <= max
}

// MASKS 子网掩码下拉的全部选项 /32–/1（MaskSelect 各页面一样，决定 2026-11-23）。
export const MASKS = Array.from({ length: 32 }, (_, i) => {
  const bits = 32 - i
  const v = (0xffffffff << (32 - bits)) >>> 0
  return { bits, mask: [24, 16, 8, 0].map((x) => (v >>> x) & 255).join('.') }
})

// maskError 子网掩码下拉的错误：'' 正确；'validate.required' / 'validate.mask' / 'mask.range'（这个位置只允许 /min–/max）。
export function maskError(v, min, max, required) {
  if (!v) return required ? 'validate.required' : ''
  const b = maskBits(v)
  if (b < 1) return 'validate.mask'
  return b < min || b > max ? 'mask.range' : ''
}

// isCIDR 判断“IP/位数”写法，如 192.168.0.1/24。
export function isCIDR(s, min = 0, max = 32) {
  const m = /^([^/]+)\/(\d{1,2})$/.exec(String(s ?? '').trim())
  return !!m && isIPv4(m[1]) && Number(m[2]) >= min && Number(m[2]) <= max
}

// isServer 判断 DNS 服务器：IP 或 IP#端口。
export function isServer(s) {
  const [ip, port, extra] = String(s ?? '').split('#')
  if (extra !== undefined || !isHostIP(ip)) return false
  return port === undefined || (/^\d{1,5}$/.test(port) && Number(port) >= 1 && Number(port) <= 65535)
}

// isMAC 判断 MAC 地址（冒号或短横线分隔，大小写均可）。
export function isMAC(s) {
  return /^([0-9a-fA-F]{2}[:-]){5}[0-9a-fA-F]{2}$/.test(String(s ?? '').trim())
}

// normMAC 统一为大写冒号格式。
export const normMAC = (s) => String(s ?? '').trim().replace(/-/g, ':').toUpperCase()

// isHTTPURL 判断 http:// 或 https:// 网址（如 Webhook 地址）：有主机名，不带账号密码，没有空白，最多 512 字。
export function isHTTPURL(s) {
  const v = String(s ?? '')
  if (!v || v.length > 512 || /\s/.test(v) || !/^https?:\/\//i.test(v)) return false
  try {
    const u = new URL(v)
    return (u.protocol === 'http:' || u.protocol === 'https:') && !!u.hostname && !u.username && !u.password
  } catch { return false }
}

// sameSubnet 判断两个地址在同一网段（如网关与 IP）。
export function sameSubnet(a, b, mask) {
  if (!isIPv4(a) || !isIPv4(b) || maskBits(mask) < 0) return false
  const m = toInt(mask)
  return ((toInt(a) & m) >>> 0) === ((toInt(b) & m) >>> 0)
}

// check 按种类校验，返回错误词条键（validate.*），通过返回空字符串。
// kind：ip（任意 IPv4）、host（主机地址）、mask（子网掩码，min/max 位数）、cidr、ip-or-cidr、server（IP 或 IP#端口）、mac
export function check(kind, value, { required = false, min, max } = {}) {
  const v = String(value ?? '').trim()
  if (!v) return required ? 'validate.required' : ''
  switch (kind) {
    case 'ip': return isIPv4(v) ? '' : 'validate.ip'
    case 'host': return isHostIP(v) ? '' : 'validate.ip'
    case 'mask': return isMask(v, min ?? 0, max ?? 32) ? '' : 'validate.mask'
    case 'cidr': return isCIDR(v, min ?? 0, max ?? 32) ? '' : 'validate.cidr'
    case 'ip-or-cidr': return isIPv4(v) || isCIDR(v, min ?? 0, max ?? 32) ? '' : 'validate.ip_or_cidr'
    case 'server': return isServer(v) ? '' : 'validate.server'
    case 'mac': return isMAC(v) ? '' : 'validate.mac'
  }
  return ''
}
