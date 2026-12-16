// 收费模块试用入口（决定 2026-11-25-待决定事项五项 第 2 条）：没装的收费模块在“模块管理”里显示“安装并申请试用”，
// 装好后打开云平台用户端这台设备的页面申请试用（管理员审核）。IPTV、智慧桌面（决定 2026-12-11-智慧桌面授权与套餐）走申请试用，各算各的；
// TR-069 是按网关免费台数，不在这里。模块清单要标 paid 才显示入口。
export const TRIAL_MODULES = ['iptv', 'smartdesk']

// canTrial 判断这一行要不要显示“安装并申请试用”：收费、没装、仓库里有、基座够新、还没有有效授权。
export function canTrial(row) {
  return !!row && TRIAL_MODULES.includes(row.name) && !!row.paid && !row.installed && !!row.available && !row.needs_core &&
    !(row.license && row.license.licensed)
}

// trialURL 返回云平台申请试用的地址（没绑定云平台时为空）：设备页面加 trial=<模块名>。
export function trialURL(lic, name) {
  const u = lic && lic.bound && lic.service ? lic.service.url || '' : ''
  return u ? u + (u.includes('?') ? '&' : '?') + 'trial=' + encodeURIComponent(name) : ''
}
