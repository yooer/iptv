// 外网拨号日志的显示：pppd、netifd 的英文日志按下表翻译（显示时翻译，旧记录也能显示中文）；
// 不认识的原样显示。每项为 [正则, 词条名]，正则的分组依次填入词条的 {a}、{b}、{c}。
import { t, te } from './i18n'

const AUTH = '(PAP|CHAP|MS-CHAP(?:-?v2)?|EAP)'
const RULES = [
  [/^Plugin (\S+) loaded\.?$/, 'plugin_loaded'],
  [/^RP-PPPoE plugin version (\S+) compiled against pppd (\S+)$/i, 'plugin_version'],
  [/^PPPoE plugin from pppd (\S+)$/i, 'plugin_from'],
  [/^pppd (\S+) started by (\S+), uid (\d+)$/, 'started'],
  [/^PPP session is (\d+)$/, 'session'],
  [/^Connected to (\S+) via interface (\S+)$/, 'connected_to'],
  [/^Using interface (\S+)$/, 'using_iface'],
  [/^Connect: (\S+) <--> (\S+)$/, 'connect'],
  [new RegExp(`^${AUTH} authentication succeeded$`, 'i'), 'auth_ok'],
  [new RegExp(`^${AUTH} authentication failed(?:: (.*))?$`, 'i'), 'auth_fail'],
  [/^Remote message: (.*)$/, 'remote_msg'],
  [/^peer from calling number (\S+) authorized$/, 'peer_authorized'],
  [/^local\s+IP address (\S+)$/, 'local_ip'],
  [/^remote IP address (\S+)$/, 'remote_ip'],
  [/^primary\s+DNS address (\S+)$/, 'dns1'],
  [/^secondary DNS address (\S+)$/, 'dns2'],
  [/^local\s+LL address (\S+)$/, 'local_ll'],
  [/^remote LL address (\S+)$/, 'remote_ll'],
  [/^Terminating on signal (\d+)\.?$/, 'signal'],
  [/^Hangup \(SIGHUP\)$/, 'sighup'],
  [/^Connection terminated\.?$/, 'terminated'],
  [/^Connect time ([\d.]+) minutes\.?$/, 'connect_time'],
  [/^Sent (\d+) bytes, received (\d+) bytes\.?$/, 'bytes'],
  [/^Modem hangup$/, 'hangup'],
  [/^LCP terminated by peer\s*(.*)$/, 'lcp_terminated'],
  [/^No response to (\d+) echo-requests$/, 'no_echo'],
  [/^Serial link appears to be disconnected\.?$/, 'link_lost'],
  [/^Timeout waiting for (PADO|PADS) packets$/, 'timeout_pad'],
  [/^Unable to complete PPPoE Discovery.*$/, 'discovery_fail'],
  [/^Exit\.?$/, 'exit'],
  [/^Couldn't increase (MTU|MRU) to (\d+)$/, 'mtu_fail'],
  [/^Overriding (mtu|mru) (\d+) to (\d+)$/, 'mtu_override'],
  [/^Script (\S+) started \(pid (\d+)\)$/, 'script_start'],
  [/^Script (\S+) finished \(pid (\d+)\), status = (\S+)$/, 'script_done'],
  [/^PADS: Service-Name: '(.*)'$/, 'pads'],
  [/^Send PPPOE Discovery V\dT\d PADT session 0x([0-9a-fA-F]+) length (\d+)$/, 'padt'],
  [/^PADT: Generic-Error: (.*)$/, 'padt_error'],
  [/^IPV6CP: timeout sending Config-Requests$/i, 'ipv6cp_timeout'],
  [/^Interface '([^']+)' is now up$/, 'if_up'],
  [/^Interface '([^']+)' is now down$/, 'if_down'],
  [/^Interface '([^']+)' has lost the connection$/, 'if_lost'],
  [/^Interface '([^']+)' is setting up now$/, 'if_setup'],
  [/^Interface '([^']+)' has link connectivity loss$/, 'if_link_loss'],
]

// dialMsg 翻译一条拨号日志；iface 把接口名换成显示名（如 wan → WAN1）。
export function dialMsg(msg, iface = (x) => x) {
  const s = String(msg || '').trim()
  for (const [re, key] of RULES) {
    const m = re.exec(s)
    if (!m || !te('logs.dial_msgs.' + key)) continue
    const [a = '', b = '', c = ''] = m.slice(1)
    return t('logs.dial_msgs.' + key, { a: key.startsWith('if_') ? iface(a) : a, b, c }).trim()
  }
  return msg
}
