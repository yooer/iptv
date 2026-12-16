// 操作日志的显示：操作代码 → 名称（基座词条或模块清单的 audit），详情里的错误码、语言代码翻译。
import { LANGS, t, te, tm } from './i18n'
import { session } from './session'

// 基座的操作代码（模块的在清单 audit 字段里）
const BASE_ACTIONS = ['setup', 'login', 'login.fail', 'logout', 'me.password', 'user.create', 'user.update', 'user.delete', 'user.password', 'user.unlock',
  'me.2fa.enable', 'me.2fa.disable', 'me.2fa.recovery', 'user.2fa.reset', 'user.2fa.policy',
  'console.reset-admin', 'upgrade.settings', 'upgrade.install', 'upgrade.rollback', 'system.factory_reset', 'module.install', 'module.uninstall',
  'backup.create', 'backup.delete', 'backup.download', 'backup.upload', 'backup.restore', 'logs.clear', 'logs.alert_read', 'system.debug', 'system.diag_download', 'system.diag_upload',
  'system.time.update', 'system.time.sync', 'system.time.manual', 'system.advanced.update', 'system.power.save', 'system.power.delete',
  'system.reboot', 'system.poweroff', 'system.power.scheduled',
  'remote.update', 'remote.confirm', 'remote.cancel', 'remote.cert_upload', 'remote.cert_reset', 'remote.unban', 'remote.cloud', 'remote.cloud_kill', 'remote.cloud_session', 'remote.cloud_wan', 'system.health.update',
  'system.push.update', 'system.push.test', 'system.push.receiver.add', 'system.push.receiver.update', 'system.push.receiver.delete', 'system.push.resend', 'system.license.activate', 'system.license.renew',
  'user.import', 'backup.note', 'system.power.import', 'module.enable', 'module.disable', 'module.restart', 'module.rollback',
  // 存储页的手动清理：基座日志中心、路由系统的网站浏览记录和抓包文件（路由系统清单里没有写这个操作名，由基座词条翻译）
  'system.storage.clean', 'router.storage.clean', 'system.hostname',
  // 定时更新（固件 1.0.3）
  'upgrade.reboot_now', 'upgrade.reboot_at', 'upgrade.cancel', 'upgrade.auto', 'upgrade.task_set', 'upgrade.task_cancel', 'upgrade.task_start', 'upgrade.task_done',
  'upgrade.task_skipped', 'upgrade.task_failed', 'upgrade.auto_done', 'upgrade.reboot_postponed', 'upgrade.reboot_scheduled',
  // 房间资料（基座 1.0.6）
  'room.create', 'room.update', 'room.delete', 'room.batch', 'room.import']

// 词条键不能含点，操作代码里的点和短横线换成下划线
const actionKey = (a) => 'audit.actions.' + a.replace(/[.-]/g, '_')

// actionLabel 返回操作名；模块的操作名在清单的 audit 字段里（中文），经清单 i18n 翻译。
export function actionLabel(a) {
  if (te(actionKey(a))) return t(actionKey(a))
  const mod = session.modules.find((m) => m.audit?.[a])
  return mod ? tm(mod, mod.audit[a]) : a
}

// detailText 翻译详情里的错误码（登录失败原因）和语言代码（创建管理员）。
export function detailText(e) {
  if (e.action === 'setup' && LANGS[e.detail]) return LANGS[e.detail]
  // 登录的第二步方式、两步验证策略开关
  if ((e.action === 'login' || e.action === 'user.2fa.policy') && e.detail && te('audit.detail.' + e.detail)) return t('audit.detail.' + e.detail)
  if (e.detail && te('errors.' + e.detail)) return t('errors.' + e.detail, { minutes: 15 })
  return e.detail
}

// actionsMatching 返回显示名包含关键字的操作代码（关键字搜索时一起传给后端）。
export function actionsMatching(q) {
  if (!q) return []
  const k = q.toLowerCase()
  const codes = new Set(BASE_ACTIONS)
  for (const m of session.modules) for (const a of Object.keys(m.audit || {})) codes.add(a)
  const out = []
  for (const a of codes) if (actionLabel(a).toLowerCase().includes(k)) out.push(a)
  return out.slice(0, 200)
}
