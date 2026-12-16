<template>
  <!-- 升级备份（一页，从上到下）：版本（升级按钮在标题右侧；当前版本的提交号和构建时间、升级通道）、新版本更新说明、
       在线升级（升级通道 正式 / 测试、升级源、离线升级包）、配置备份（每行可直接下载、恢复；来源设备的机器码和 MAC）、恢复出厂 -->
  <PageHeader :title="$t('menu.upgrade')" :hint="$t('upgrade.page_hint2')" />
  <Note v-if="!st.ready && st.note" kind="warn" class="up-gap">{{ $t('upgrade.not_ready') }}</Note>
  <Note v-if="st.cloud_off" kind="info" class="up-gap">{{ $t('upgrade.cloud_off') }}</Note>
  <Note v-if="st.pending" kind="info" class="up-gap">{{ $t('upgrade.pending') }}</Note>
  <!-- 新版本已写入、等待重启切换（固件 1.0.3）：现在重启、改时间、取消；云平台定时更新任务写入的只能现在重启 -->
  <Note v-if="st.staged" kind="warn" class="up-gap">
    <div class="up-staged">
      <span>{{ stagedText }}</span>
      <span class="up-ops">
        <ConfirmButton btn-class="btn sm pri" :danger="false" :ok-text="$t('upgrade.reboot_now')" :message="$t('upgrade.reboot_now_confirm', { v: st.staged.to })" :action="rebootNow">
          <Icon name="power" :size="14" />{{ $t('upgrade.reboot_now') }}
        </ConfirmButton>
        <template v-if="!cloudStaged">
          <button type="button" class="btn sm" @click="openAt"><Icon name="clock" :size="14" />{{ $t('upgrade.change_time') }}</button>
          <ConfirmButton btn-class="btn sm" :ok-text="$t('upgrade.cancel_staged')" :message="$t('upgrade.cancel_staged_confirm', { v: st.staged.to, cur: st.version })" :action="cancelStaged">
            <Icon name="x" :size="14" />{{ $t('upgrade.cancel_staged') }}
          </ConfirmButton>
        </template>
      </span>
    </div>
  </Note>
  <Note v-if="!st.job.running && st.job.phase === 'error'" kind="bad" class="up-gap">{{ $t('upgrade.failed') }}：{{ errText({ code: st.job.error }) }}</Note>

  <Card :title="$t('upgrade.version')" icon="up-circle">
    <template #actions>
      <button type="button" class="btn" :class="{ busy: busy === 'check' }" :disabled="!!busy || !st.ready" @click="check"><Icon name="refresh" :size="14" /><span class="t">{{ $t('upgrade.check') }}</span></button>
      <button v-if="st.latest" type="button" class="btn pri" :disabled="!!busy || !canInstall" @click="askInstall('online', st.latest.version)">
        <Icon name="upload" :size="14" />{{ $t('upgrade.upgrade_to', { v: st.latest.version }) }}
      </button>
    </template>
    <KV grid :items="[
      [$t('upgrade.current'), '', 'cur'], [$t('upgrade.latest'), '', 'latest'], [$t('upgrade.other_sys'), '', 'prev'], [$t('upgrade.checked'), '', 'checked'],
      [$t('upgrade.commit'), info.commit, 'commit'], [$t('upgrade.build_time'), buildTime], [$t('upgrade.channel'), $t('upgrade.ch_' + (st.channel || 'stable'))],
    ]">
      <template #commit><span class="mono">{{ info.commit || '—' }}</span></template>
      <template #cur><span class="num">{{ st.version || '-' }}</span> <Chip v-if="st.slot">{{ $t('upgrade.slot', { slot: st.slot.toUpperCase() }) }}</Chip></template>
      <template #latest>
        <template v-if="st.latest"><span class="num">{{ st.latest.version }}</span> <Chip tone="info">{{ $t('upgrade.new_badge') }}</Chip></template>
        <span v-else class="faint">{{ st.checked ? $t('upgrade.up_to_date') : '—' }}</span>
      </template>
      <template #prev>
        <template v-if="st.previous"><span class="num">{{ st.previous }}</span><span class="faint">{{ $t('upgrade.can_rollback') }}</span></template>
        <span v-else class="faint">{{ $t('common.none') }}</span>
        <ConfirmButton v-if="st.previous && st.ready && !st.pending" btn-class="btn link" :danger="false" :ok-text="$t('upgrade.rollback')"
          :message="$t('upgrade.rollback_confirm', { v: st.previous })" :action="rollback">
          <Icon name="arrow-back-up" :size="14" />{{ $t('upgrade.rollback') }}
        </ConfirmButton>
      </template>
      <template #checked>
        <span class="num" :title="st.checked ? datetime(st.checked) : ''">{{ st.checked ? relTime(st.checked) : $t('upgrade.never') }}</span>
        <span v-if="st.check_error" class="sub2 danger-t">{{ errText({ code: st.check_error }) }}</span>
      </template>
    </KV>
    <div v-if="st.job.running || st.job.phase === 'reboot'" class="up-prog">
      <div class="up-prog-t"><span>{{ $t('upgrade.phase_' + st.job.phase, { v: st.job.target }) }}</span><span class="num">{{ progress }}%</span></div>
      <div class="bar"><i :style="{ width: progress + '%' }" /></div>
    </div>
  </Card>

  <!-- 新版本的更新说明（每行一条） -->
  <Card v-if="st.latest" :title="$t('upgrade.notes_title', { v: st.latest.version })" :sub="st.latest.date ? $t('upgrade.released', { t: relTime(st.latest.date) }) : ''">
    <ul v-if="noteLines.length" class="up-notes">
      <li v-for="(x, i) in noteLines" :key="i">{{ x }}</li>
    </ul>
    <span v-else class="faint">{{ $t('upgrade.no_notes') }}</span>
  </Card>

  <Card :title="$t('upgrade.online')" icon="up-circle" collapsible collapse-key="sys.up.online" flush>
    <div class="srows">
      <div class="srow">
        <div class="sl"><b>{{ $t('upgrade.channel') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('upgrade.channel_hint') }}</span></div></div>
        <div class="ctl">
          <Seg :model-value="st.channel || 'stable'" :options="[{ value: 'stable', label: $t('upgrade.ch_stable'), disabled: !st.ready }, { value: 'beta', label: $t('upgrade.ch_beta'), disabled: !st.ready }]"
            @update:model-value="setChannel" />
        </div>
      </div>
      <!-- 升级源：云平台版本管理（默认）或自定义升级源地址 -->
      <div class="srow">
        <div class="sl"><b>{{ $t('upgrade.source2') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ st.mode === 'cloud' ? $t('upgrade.source_hint_cloud') : $t('upgrade.source_hint2') }}</span></div></div>
        <div class="ctl">
          <Chip v-if="st.mode === 'cloud'" tone="info">{{ $t('upgrade.mode_cloud') }}</Chip>
          <span v-else class="mono up-src" :class="{ faint: !st.source }">{{ st.source || $t('upgrade.source_none') }}</span>
          <button type="button" class="btn" @click="openSource"><Icon name="edit" :size="14" />{{ $t('common.edit') }}</button>
        </div>
      </div>
      <div class="srow">
        <div class="sl"><b>{{ $t('upgrade.offline') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('upgrade.offline_hint') }}</span></div></div>
        <div class="ctl">
          <button type="button" class="btn" :class="{ busy: busy === 'upload' }" :disabled="!!busy || !st.ready" @click="pick">{{ $t('upgrade.pick_pkg') }}</button>
          <input ref="file" type="file" accept=".tar" class="sr-only" tabindex="-1" aria-hidden="true" @change="uploadFirmware" />
        </div>
      </div>
    </div>
  </Card>

  <!-- 本地自动更新（固件 1.0.3，出厂关闭）：每天在时间段里检查正式版，先更新模块再更新固件 -->
  <Card :title="$t('upgrade.auto_title')" icon="clock" collapsible collapse-key="sys.up.auto" flush>
    <template #actions>
      <button type="button" class="btn pri" :class="{ busy: af.busy }" :disabled="!autoDirty || !st.ready" @click="saveAuto">{{ $t('common.save') }}</button>
    </template>
    <div class="srows">
      <div class="srow">
        <div class="sl"><b>{{ $t('upgrade.auto_enable') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('upgrade.auto_hint') }}</span></div></div>
        <div class="ctl"><Switch id="up-auto" v-model="af.f.enabled" :disabled="!st.ready" :label="$t('upgrade.auto_enable')" /></div>
      </div>
      <div class="srow">
        <div class="sl"><b>{{ $t('upgrade.auto_window') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('upgrade.auto_window_hint') }}</span></div></div>
        <div class="ctl up-win" :class="{ 'has-err': af.tried && windowBad }">
          <input v-model="af.f.start" type="time" class="inp up-time" :class="{ err: af.tried && windowBad }" :aria-label="$t('upgrade.auto_from')" required />
          <span class="faint">–</span>
          <input v-model="af.f.end" type="time" class="inp up-time" :class="{ err: af.tried && windowBad }" :aria-label="$t('upgrade.auto_to')" required />
        </div>
      </div>
      <div class="srow">
        <div class="sl"><b>{{ $t('upgrade.auto_scope') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('upgrade.auto_scope_hint') }}</span></div></div>
        <div class="ctl">
          <label class="check-row"><input v-model="af.f.modules" type="checkbox" class="chk" />{{ $t('upgrade.auto_modules') }}</label>
          <label class="check-row"><input v-model="af.f.firmware" type="checkbox" class="chk" />{{ $t('upgrade.auto_firmware') }}</label>
        </div>
      </div>
      <div v-if="auto.enabled" class="srow">
        <div class="sl"><b>{{ $t('upgrade.auto_next') }}</b></div>
        <div class="ctl">
          <span class="num">{{ auto.next ? datetime(auto.next) + ' – ' + datetime(auto.next_end) : '—' }}</span>
          <span v-if="auto.last_done" class="faint">{{ $t('upgrade.auto_last', { t: datetime(Date.parse(auto.last_done) / 1000) }) }}</span>
        </div>
      </div>
    </div>
    <div v-if="(af.tried && autoBad) || af.error" class="up-pad">
      <Note kind="bad">{{ af.error || (windowBad ? $t('upgrade.auto_bad_window') : $t('upgrade.auto_bad_scope')) }}</Note>
    </div>
  </Card>

  <!-- 云平台下发的定时更新任务（固件 1.0.3）：没开始的可以在本地取消（报回云平台） -->
  <Card v-if="tasks.length" :title="$t('upgrade.tasks_title')" icon="calendar" :sub="$t('upgrade.tasks_sub')" collapsible collapse-key="sys.up.tasks" flush>
    <div class="tbl-wrap">
      <table class="tbl">
        <thead>
          <tr><th>{{ $t('upgrade.task_window') }}</th><th>{{ $t('upgrade.task_content') }}</th><th>{{ $t('upgrade.task_state') }}</th><th class="hide-sm">{{ $t('upgrade.task_by') }}</th><th /></tr>
        </thead>
        <tbody>
          <tr v-for="x in tasks" :key="x.id">
            <td class="num">{{ datetime(x.start) }}<span class="sub2">{{ $t('upgrade.task_until', { t: datetime(x.end) }) }}</span></td>
            <td>
              <div v-for="(it, i) in taskItems(x)" :key="i">{{ it.name || $t('upgrade.task_fw') }} <span class="mono">{{ it.from ? it.from + ' → ' : '' }}{{ it.to }}</span>
                <Chip v-if="it.result" :tone="{ ok: 'ok', failed: 'bad', skipped: '' }[it.result]">{{ $t('upgrade.item_' + it.result) }}</Chip></div>
              <span v-if="x.note" class="sub2">{{ x.note }}</span>
            </td>
            <td>
              <Chip :tone="taskTone(x.state)">{{ $t('upgrade.ts_' + x.state) }}</Chip>
              <span v-if="x.reason" class="sub2">{{ te('upgrade.tr_' + x.reason) ? $t('upgrade.tr_' + x.reason) : x.reason }}</span>
              <span v-if="x.detail" class="sub2 faint">{{ x.detail }}</span>
            </td>
            <td class="hide-sm">{{ x.from_by || '—' }}<span v-if="x.state === 'cancelled' && x.by" class="sub2">{{ $t('upgrade.task_cancel_by', { u: x.by }) }}</span></td>
            <td class="r">
              <ConfirmButton v-if="x.pending" btn-class="btn link" :ok-text="$t('upgrade.task_cancel')" :message="$t('upgrade.task_cancel_confirm')" :action="() => cancelTask(x)">
                <Icon name="x" :size="14" />{{ $t('upgrade.task_cancel') }}
              </ConfirmButton>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </Card>

  <!-- 配置备份：点一行（或“编辑”）看详情、改备注、下载（加密）、恢复 -->
  <ZqList ref="list" :rows="backups" :loaded="bkLoaded" store-key="backups" :title="$t('upgrade.tab_backup')" :sub="$t('backup.hint2')" icon="database"
    collapsible collapse-key="sys.up.backup" :columns="bkColumns" :placeholder="$t('backup.search')" :add-label="$t('backup.create')" :empty-text="$t('backup.empty')" empty-icon="database"
    :name-key="(b) => b.note || datetime(b.created)" :delete-message="(n) => (n > 1 ? $t('backup.delete_many', { n }) : $t('backup.delete_confirm'))"
    :delete-action="removeBackups" :row-delete="false" :row-class="(b) => (b.warnings?.length ? 'zq-row-warn' : '')" @add="openCreate" @edit="openEdit">
    <template #actions>
      <button type="button" class="btn zl-io" @click="openUpload"><Icon name="upload" :size="15" /><span class="t">{{ $t('backup.upload') }}</span></button>
    </template>
    <template #cell-kind="{ row }"><Chip :tone="row.kind === 'auto' ? 'info' : ''">{{ $t('backup.kind2_' + row.kind) }}</Chip></template>
    <template #cell-note="{ row }">{{ row.note || '—' }} <Chip v-for="w in row.warnings" :key="w" tone="warn">{{ $t('backup.warn_' + w) }}</Chip></template>
    <!-- 来源设备：备份时的主机名，下面小字写机器码 -->
    <template #cell-hostname="{ row }">{{ row.hostname || '—' }}<span v-if="row.machine_code" class="sub2 mono" :class="{ 'warn-t': row.warnings?.includes('other_device') }">{{ row.machine_code }}</span></template>
    <!-- 行内操作：下载（加密）；更多里恢复、删除 -->
    <template #ops="{ row }">
      <button type="button" class="btn link" :title="$t('backup.download')" @click.stop="openDownload(row)"><Icon name="download" :size="14" /><span class="t">{{ $t('backup.download') }}</span></button>
      <MoreMenu :items="[
        { label: $t('backup.restore'), icon: 'restore', danger: true, confirm: restoreMessage(row), action: () => restore(row) },
        { sep: true },
        { label: $t('common.delete'), icon: 'trash', danger: true, action: () => list.askDelete([row]) },
      ]" />
    </template>
  </ZqList>

  <!-- 恢复出厂（默认折叠） -->
  <Card :title="$t('upgrade.tab_factory')" icon="alert-triangle" :sub="$t('factory.desc')" collapsible collapse-key="sys.up.factory" :collapsed="true">
    <ul class="up-list">
      <li>{{ $t('factory.erase') }}</li>
      <li>{{ $t('factory.keep') }}</li>
      <li>{{ $t('factory.after') }}</li>
    </ul>
    <ConfirmButton btn-class="btn danger" :ok-text="$t('factory.button')" :message="$t('factory.confirm')" :action="factoryReset"><Icon name="alert-triangle" :size="14" />{{ $t('factory.button') }}</ConfirmButton>
  </Card>

  <!-- 备份详情：概况、备注、下载 / 恢复（只能按钮关闭） -->
  <Drawer :open="be.open" icon="database" :title="be.row ? (be.row.note || datetime(be.row.created)) : ''" :sub="be.row ? relTime(be.row.created) + ' · ' + $t('backup.kind2_' + be.row.kind) : ''" @close="be.open = false">
    <template v-if="be.row">
      <DrawerSection :title="$t('backup.sec_overview')">
        <KV grid :items="[[$t('backup.time'), datetime(be.row.created)], [$t('backup.kind'), $t('backup.kind2_' + be.row.kind)], [$t('backup.version'), be.row.version],
          [$t('backup.size'), bytes(be.row.size)]]" />
      </DrawerSection>
      <!-- 来源设备：主机名、机器码、备份时的网口 MAC；来自其他设备、网口不同时提示 -->
      <DrawerSection :title="$t('backup.sec_source')">
        <Note v-for="w in be.row.warnings || []" :key="w" kind="warn" class="up-gap">{{ $t('backup.warn_' + w + '_long') }}</Note>
        <KV :items="[[$t('backup.device'), be.row.hostname], [$t('backup.machine_code'), be.row.machine_code, 'mc'], [$t('backup.macs'), '', 'macs']]" label-width="96px">
          <template #mc><span class="mono">{{ be.row.machine_code || '—' }}</span><span v-if="be.row.machine_code && be.row.machine_code === info.machine_code" class="faint">{{ $t('backup.this_device') }}</span></template>
          <template #macs><span v-if="be.row.macs?.length" class="mono up-macs">{{ be.row.macs.join('  ') }}</span><span v-else class="faint">—</span></template>
        </KV>
      </DrawerSection>
      <DrawerSection :title="$t('backup.sec_settings')">
        <div class="form">
          <div class="fld">
            <label for="bk-enote">{{ $t('backup.note') }}</label>
            <input id="bk-enote" v-model.trim="be.note" class="inp" maxlength="64" :placeholder="$t('backup.note_ph')" />
          </div>
          <Note v-if="be.error" kind="bad">{{ be.error }}</Note>
        </div>
      </DrawerSection>
      <DrawerSection :title="$t('backup.sec_ops')">
        <div class="up-ops">
          <button type="button" class="btn" @click="openDownload(be.row)"><Icon name="download" :size="14" />{{ $t('backup.download_enc') }}</button>
          <ConfirmButton btn-class="btn danger" :ok-text="$t('backup.restore')" :message="restoreMessage(be.row)" :action="() => restore(be.row)"><Icon name="restore" :size="14" />{{ $t('backup.restore') }}</ConfirmButton>
        </div>
      </DrawerSection>
    </template>
    <template #footer>
      <button type="button" class="btn danger start" @click="list.askDelete([be.row])"><Icon name="trash" :size="14" />{{ $t('common.delete') }}</button>
      <button type="button" class="btn ghost" @click="be.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: be.busy }" :disabled="be.note === (be.row?.note || '')" @click="saveNote">{{ $t('common.save') }}</button>
    </template>
  </Drawer>

  <!-- 升级服务器 -->
  <Drawer :open="src.open" icon="world" :title="$t('upgrade.source_title')" :sub="src.mode === 'cloud' ? $t('upgrade.source_hint_cloud') : $t('upgrade.source_hint')" @close="src.open = false">
    <div class="form">
      <div class="fld">
        <label>{{ $t('upgrade.mode') }}</label>
        <Seg v-model="src.mode" :options="[{ value: 'cloud', label: $t('upgrade.mode_cloud'), disabled: !st.cloud }, { value: 'custom', label: $t('upgrade.mode_custom') }]" />
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ src.mode === 'cloud' ? $t('upgrade.mode_cloud_hint') : (st.cloud ? $t('upgrade.mode_custom_hint') : st.cloud_off ? $t('upgrade.cloud_off') : $t('upgrade.mode_no_cloud')) }}</span></div>
      </div>
      <div v-if="src.mode === 'custom'" class="fld" :class="{ 'has-err': srcBad }">
        <label for="up-src">{{ $t('upgrade.source') }}</label>
        <input id="up-src" v-model.trim="src.value" class="inp mono" maxlength="256" placeholder="http://upgrade.example.com/zhuoqu/" @input="src.tried = false" />
        <div class="err-t">{{ $t('push.bad_url') }}</div>
      </div>
      <Note v-if="src.error" kind="bad">{{ src.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="src.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: src.busy }" @click="saveSource">{{ $t('common.save') }}</button>
    </template>
  </Drawer>

  <!-- 离线升级包：确认后安装 -->
  <Modal :open="up.open" :title="$t('upgrade.upload_title')" @close="up.open = false">
    <template v-if="up.info?.firmware">
      <p><b>{{ $t('upgrade.new_version', { v: up.info.firmware.version }) }}</b></p>
      <div class="muted up-pre">{{ up.info.firmware.notes || $t('upgrade.no_notes') }}</div>
    </template>
    <p v-else class="muted">{{ $t('upgrade.upload_no_firmware') }}</p>
    <template #footer>
      <button type="button" class="btn ghost" @click="up.open = false">{{ $t('common.cancel') }}</button>
      <button v-if="up.info?.firmware" type="button" class="btn pri" :disabled="!canInstall" @click="up.open = false; askInstall('upload', up.info.firmware.version)">{{ $t('upgrade.next') }}</button>
    </template>
  </Modal>

  <!-- 创建备份 -->
  <Drawer :open="cr.open" icon="database" :title="$t('backup.create')" :sub="$t('backup.create_hint')" @close="cr.open = false">
    <div class="form">
      <div class="fld">
        <label for="bk-note">{{ $t('backup.note') }}</label>
        <input id="bk-note" v-model.trim="cr.note" class="inp" maxlength="64" :placeholder="$t('backup.note_ph')" />
      </div>
      <Note v-if="cr.error" kind="bad">{{ cr.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="cr.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: cr.busy }" @click="createBackup">{{ $t('common.ok') }}</button>
    </template>
  </Drawer>

  <!-- 下载备份（加密） -->
  <Drawer :open="dl.open" icon="download" :title="$t('backup.download')" :sub="dl.sub" @close="dl.open = false">
    <div class="form">
      <div class="fld" :class="{ 'has-err': dl.tried && pwBad(dl.password) }">
        <label class="req" for="bk-dpw">{{ $t('backup.password') }}</label>
        <PasswordInput id="bk-dpw" v-model="dl.password" autocomplete="new-password" />
        <div class="err-t">{{ $t('backup.password_bad') }}</div>
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('backup.password_hint') }}</span></div>
      </div>
      <Note v-if="dl.error" kind="bad">{{ dl.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="dl.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: dl.busy }" @click="doDownload">{{ $t('backup.download') }}</button>
    </template>
  </Drawer>

  <!-- 上传备份 -->
  <Drawer :open="ul.open" icon="upload" :title="$t('backup.upload')" :sub="$t('backup.upload_sub')" @close="ul.open = false">
    <div class="form">
      <div class="fld" :class="{ 'has-err': ul.tried && !ul.file }">
        <label class="req" for="bk-file">{{ $t('backup.file') }}</label>
        <input id="bk-file" type="file" accept=".zqbak" class="inp" @change="(e) => (ul.file = e.target.files[0] || null)" />
        <div class="err-t">{{ $t('backup.pick_file') }}</div>
      </div>
      <div class="fld" :class="{ 'has-err': ul.tried && pwBad(ul.password) }">
        <label class="req" for="bk-upw">{{ $t('backup.password') }}</label>
        <PasswordInput id="bk-upw" v-model="ul.password" autocomplete="off" />
        <div class="err-t">{{ $t('backup.password_bad') }}</div>
      </div>
      <Note v-if="ul.error" kind="bad">{{ ul.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="ul.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: ul.busy }" @click="doUpload">{{ $t('backup.upload') }}</button>
    </template>
  </Drawer>

  <!-- 顶栏“发现新版本”里点“立即升级”进来（?install=1）：直接弹出升级确认（一键升级基座） -->
  <!-- 升级确认（在线、离线、顶栏一键升级共用）：写完立即重启或定时重启（固件 1.0.3） -->
  <Modal :open="ins.open" :title="$t('upgrade.upgrade_to', { v: ins.version })" @close="ins.open = false">
    <div class="form">
      <div class="fld">
        <label>{{ $t('upgrade.reboot_mode') }}</label>
        <Seg v-model="ins.reboot" :options="[{ value: 'now', label: $t('upgrade.reboot_opt_now') }, { value: 'at', label: $t('upgrade.reboot_opt_at') }]" />
      </div>
      <div v-if="ins.reboot === 'at'" class="fld" :class="{ 'has-err': ins.tried && atBad(ins.at) }">
        <label class="req" for="up-at">{{ $t('upgrade.reboot_time') }}</label>
        <input id="up-at" v-model="ins.at" type="datetime-local" class="inp up-dt" />
        <div class="err-t">{{ $t('errors.upgrade.bad_reboot_at') }}</div>
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('upgrade.reboot_time_hint') }}</span></div>
      </div>
      <Note kind="warn">{{ ins.reboot === 'at' ? $t('upgrade.install_confirm_at', { v: ins.version }) : $t('upgrade.install_confirm', { v: ins.version }) }}</Note>
      <Note v-if="ins.error" kind="bad">{{ ins.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="ins.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: busy === 'install' }" :disabled="!!busy" @click="doInstall">{{ $t('upgrade.install') }}</button>
    </template>
  </Modal>

  <!-- 改等待中新版本的重启时间 -->
  <Modal :open="atm.open" :title="$t('upgrade.change_time')" size="sm" @close="atm.open = false">
    <div class="form">
      <div class="fld" :class="{ 'has-err': atm.tried && atBad(atm.at) }">
        <label class="req" for="up-at2">{{ $t('upgrade.reboot_time') }}</label>
        <input id="up-at2" v-model="atm.at" type="datetime-local" class="inp up-dt" />
        <div class="err-t">{{ $t('errors.upgrade.bad_reboot_at') }}</div>
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('upgrade.reboot_time_hint') }}</span></div>
      </div>
      <Note v-if="atm.error" kind="bad">{{ atm.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="atm.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: atm.busy }" @click="saveAt">{{ $t('common.save') }}</button>
    </template>
  </Modal>

  <!-- 设备重启中：等它恢复后自动刷新页面 -->
  <Modal :open="rebooting" :title="$t('upgrade.rebooting_title')" size="sm" @close="() => {}">
    <p class="up-reboot"><Icon name="refresh" :size="16" class="zq-spin" />{{ $t('upgrade.rebooting') }}</p>
  </Modal>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { usePoll } from '../poll'
import { get, post, put, del, upload, download } from '../api'
import { errText, t, te } from '../i18n'
import { bytes, datetime, relTime } from '../format'
import { toast, toastError } from '../toast'
import { isHTTPURL } from '../validate'
import Card from '../components/Card.vue'
import Icon from '../components/Icon.vue'
import DrawerSection from '../components/DrawerSection.vue'
import Chip from '../components/Chip.vue'
import ConfirmButton from '../components/ConfirmButton.vue'
import Drawer from '../components/Drawer.vue'
import KV from '../components/KV.vue'
import Modal from '../components/Modal.vue'
import MoreMenu from '../components/MoreMenu.vue'
import Seg from '../components/Seg.vue'
import Switch from '../components/Switch.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import ZqList from '../components/ZqList.vue'
import PasswordInput from './PasswordInput.vue'

const st = ref({ job: {}, ready: false })
// 等待重启的新版本有变化时通知顶栏（UpgradePop）刷新
watch(() => JSON.stringify(st.value.staged || null), (v, o) => { if (o !== undefined) window.dispatchEvent(new Event('zq-upgrade')) })
// 当前固件的提交号、构建时间、机器码（/system/info）
const info = ref({})
const buildTime = computed(() => {
  const v = info.value.build_time
  if (!v) return ''
  const ms = Date.parse(v)
  return Number.isNaN(ms) ? v : datetime(ms / 1000)
})
const backups = ref([])
const bkLoaded = ref(false)
const busy = ref('')
const file = ref(null)
const list = ref(null)
const rebooting = ref(false)
const src = reactive({ open: false, mode: 'custom', value: '', busy: false, error: '', tried: false })
const up = reactive({ open: false, info: null })
const cr = reactive({ open: false, note: '', busy: false, error: '' })
const dl = reactive({ open: false, id: '', sub: '', password: '', busy: false, error: '', tried: false })
const ul = reactive({ open: false, file: null, password: '', busy: false, error: '', tried: false })
let timer = null

const progress = computed(() => {
  const j = st.value.job
  if (j.phase === 'download') return j.total ? Math.round((j.done / j.total) * 80) : 0
  return { backup: 85, write: 92, reboot: 100 }[j.phase] || 0
})

async function load() {
  try {
    st.value = await get('/system/upgrade')
    if (st.value.job.phase === 'reboot') waitReboot()
  } catch (e) {
    if (e.code !== 'system.unavailable') toastError(e)
  }
}
async function loadBackups() {
  try { backups.value = await get('/backups') } catch (e) { toastError(e) }
  bkLoaded.value = true
}
// 更新说明：每行一条（去掉行首的“- ”“• ”）
const noteLines = computed(() => String(st.value.latest?.notes || '').split('\n').map((x) => x.replace(/^\s*[-*•·]\s*/, '').trim()).filter(Boolean))

async function run(kind, fn) {
  busy.value = kind
  try { await fn() } catch (e) { toastError(e) } finally { busy.value = '' }
}
const check = () => run('check', async () => { st.value = await post('/system/upgrade/check') })
// 能不能开始升级：已有等待重启的新版本时先处理它
const canInstall = computed(() => st.value.ready && !st.value.pending && !st.value.job.running && !st.value.staged)

// ---------- 升级确认：立即重启或定时重启（固件 1.0.3） ----------
const ins = reactive({ open: false, from: 'online', version: '', reboot: 'now', at: '', tried: false, error: '' })
// datetime-local 的值（本电脑时区）↔ Unix 秒
const pad = (n) => String(n).padStart(2, '0')
function toLocalInput(sec) { const d = new Date(sec * 1000); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}` }
const fromLocalInput = (v) => { const ms = Date.parse(v); return Number.isNaN(ms) ? 0 : Math.floor(ms / 1000) }
// 和后端一样：1 分钟之后、30 天之内
function atBad(v) { const s = fromLocalInput(v); const now = Date.now() / 1000; return !s || s < now + 60 || s > now + 30 * 86400 }
// 默认定到今晚（明天）03:00
function defaultAt() { const d = new Date(); d.setHours(3, 0, 0, 0); if (d.getTime() < Date.now() + 3600e3) d.setDate(d.getDate() + 1); return toLocalInput(d.getTime() / 1000) }
function askInstall(from, version) { Object.assign(ins, { open: true, from, version, reboot: 'now', at: defaultAt(), tried: false, error: '' }) }
async function doInstall() {
  ins.tried = true
  if (ins.reboot === 'at' && atBad(ins.at)) return
  // 在线升级带上页面确认的版本：后端重新检查后最新版本变了就不升级（upgrade.changed），刷新后再确认
  const body = { from: ins.from, version: ins.from === 'online' ? ins.version : '', reboot: ins.reboot }
  if (ins.reboot === 'at') body.at = fromLocalInput(ins.at)
  busy.value = 'install'
  ins.error = ''
  try {
    st.value = await post('/system/upgrade/install', body)
    ins.open = false
  } catch (e) {
    if (e.code === 'upgrade.changed') load()
    ins.error = errText(e)
  } finally { busy.value = '' }
}

// ---------- 等待重启的新版本 ----------
const cloudStaged = computed(() => !!st.value.staged?.task && st.value.staged.task !== 'auto')
const stagedText = computed(() => {
  const g = st.value.staged
  if (!g) return ''
  if (g.reboot_at) return t('upgrade.staged_at', { v: g.to, t: datetime(g.reboot_at) })
  return t(cloudStaged.value || g.task === 'auto' ? 'upgrade.staged_task' : 'upgrade.staged_wait', { v: g.to })
})
async function rebootNow() {
  try { await post('/system/upgrade/reboot-now'); waitReboot() } catch (e) { toastError(e); load() }
}
async function cancelStaged() {
  try { st.value = await del('/system/upgrade/pending'); toast(t('upgrade.cancelled')) } catch (e) { toastError(e); load() }
}
const atm = reactive({ open: false, at: '', busy: false, tried: false, error: '' })
function openAt() { Object.assign(atm, { open: true, at: st.value.staged?.reboot_at ? toLocalInput(st.value.staged.reboot_at) : defaultAt(), busy: false, tried: false, error: '' }) }
async function saveAt() {
  atm.tried = true
  if (atBad(atm.at)) return
  atm.busy = true
  atm.error = ''
  try { st.value = await put('/system/upgrade/pending', { at: fromLocalInput(atm.at) }); atm.open = false; toast(t('common.saved')) } catch (e) { atm.error = errText(e) } finally { atm.busy = false }
}

// ---------- 本地自动更新 ----------
const auto = ref({})
const af = reactive({ f: { enabled: false, start: '03:00', end: '05:00', firmware: true, modules: true }, busy: false, tried: false, error: '' })
const AUTO_KEYS = ['enabled', 'start', 'end', 'firmware', 'modules']
const autoDirty = computed(() => AUTO_KEYS.some((k) => af.f[k] !== auto.value[k]))
const mins = (hm) => { const m = /^(\d{2}):(\d{2})$/.exec(hm || ''); return m ? +m[1] * 60 + +m[2] : -1 }
// 时间段至少 30 分钟（可以跨零点），开始和结束不能相同
const windowBad = computed(() => {
  const a = mins(af.f.start), b = mins(af.f.end)
  if (a < 0 || b < 0 || a === b) return true
  return ((b - a + 1440) % 1440) < 30
})
const autoBad = computed(() => windowBad.value || (!af.f.firmware && !af.f.modules))
async function loadAuto() {
  try {
    auto.value = await get('/system/upgrade/auto')
    AUTO_KEYS.forEach((k) => { af.f[k] = auto.value[k] })
  } catch (e) { if (e.code !== 'system.unavailable') toastError(e) }
}
async function saveAuto() {
  af.tried = true
  af.error = ''
  if (autoBad.value) return
  af.busy = true
  try {
    auto.value = await put('/system/upgrade/auto', { ...af.f })
    af.tried = false
    toast(t('common.saved'))
  } catch (e) { af.error = errText(e) } finally { af.busy = false }
}

// ---------- 云平台定时更新任务 ----------
const tasks = ref([])
async function loadTasks() {
  try { tasks.value = (await get('/system/upgrade/tasks')).items || [] } catch { tasks.value = [] }
}
const taskItems = (x) => [...(x.firmware ? [x.firmware] : []), ...(x.modules || [])]
const taskTone = (s) => ({ pending: 'info', running: 'warn', rebooting: 'warn', done: 'ok', failed: 'bad' }[s] || '')
async function cancelTask(x) {
  try { await del(`/system/upgrade/tasks/${encodeURIComponent(x.id)}`); toast(t('upgrade.task_cancelled')) } catch (e) { toastError(e) }
  loadTasks()
}
async function rollback() {
  await run('rollback', async () => { await post('/system/upgrade/rollback'); waitReboot() })
}

const pick = () => file.value.click()
async function uploadFirmware(e) {
  const f = e.target.files[0]
  e.target.value = ''
  if (!f) return
  const form = new FormData()
  form.append('file', f)
  await run('upload', async () => { up.info = await upload('/system/upgrade/upload', form); up.open = true })
}

// 升级服务器：留空表示不在线检查；填写时应为 http(s) 网址（后端再校验）
const srcBad = computed(() => src.mode === 'custom' && src.tried && !!src.value && !isHTTPURL(src.value))
function openSource() { Object.assign(src, { open: true, mode: st.value.mode || 'custom', value: st.value.source || '', error: '', tried: false }) }
async function saveSource() {
  src.tried = true
  if (srcBad.value) return
  src.busy = true
  try {
    await put('/system/upgrade/settings', { mode: src.mode, source: src.value, channel: st.value.channel || 'stable' })
    src.open = false
    toast(t('common.saved'))
    load()
  } catch (e) { src.error = errText(e) } finally { src.busy = false }
}

// 升级通道：正式 / 测试，改了立即保存（升级源不变），之后重新检查新版本
async function setChannel(ch) {
  if (ch === (st.value.channel || 'stable')) return
  try {
    await put('/system/upgrade/settings', { mode: st.value.mode || 'custom', source: st.value.source || '', channel: ch })
    toast(t('upgrade.channel_saved', { c: t('upgrade.ch_' + ch) }))
    await load()
    if (st.value.mode === 'cloud' || st.value.source) check()
  } catch (e) { toastError(e) }
}

// 设备重启后自动刷新页面
function waitReboot() {
  if (rebooting.value) return
  rebooting.value = true
  timer?.stop()
  setTimeout(function poll() {
    fetch('/api/health', { cache: 'no-store' }).then((r) => (r.ok ? location.reload() : setTimeout(poll, 3000))).catch(() => setTimeout(poll, 3000))
  }, 20000)
}

// ---------- 配置备份 ----------
const bkColumns = computed(() => [
  { key: 'created', label: t('backup.time'), class: 'num', format: (v) => relTime(v), csv: (b) => datetime(b.created) },
  { key: 'kind', label: t('backup.kind'), hide: 'sm', csv: (b) => t('backup.kind2_' + b.kind) },
  { key: 'note', label: t('backup.note'), class: 'wrap', csv: (b) => b.note || '' },
  { key: 'version', label: t('backup.version'), class: 'num', hide: 'md' },
  { key: 'hostname', label: t('backup.device'), hide: 'md', csv: (b) => [b.hostname, b.machine_code].filter(Boolean).join(' ') },
  { key: 'size', label: t('backup.size'), class: 'r num', hide: 'sm', format: (v) => bytes(v) },
])
function openCreate() { Object.assign(cr, { open: true, note: '', error: '' }) }
// 备份详情：改备注（PUT /backups/{id}）
const be = reactive({ open: false, row: null, note: '', busy: false, error: '' })
function openEdit(b) { Object.assign(be, { open: true, row: b, note: b.note || '', error: '' }) }
async function saveNote() {
  be.busy = true
  be.error = ''
  try {
    await put(`/backups/${be.row.id}`, { note: be.note })
    toast(t('common.saved'))
    be.open = false
    loadBackups()
  } catch (e) { be.error = errText(e) } finally { be.busy = false }
}
async function createBackup() {
  cr.busy = true
  try { await post('/backups', { note: cr.note }); cr.open = false; toast(t('backup.created')); loadBackups() } catch (e) { cr.error = errText(e) } finally { cr.busy = false }
}
// 备份密码 8–64 位（后端再校验）
const pwBad = (p) => [...(p || '')].length < 8 || [...p].length > 64
function openDownload(b) { Object.assign(dl, { open: true, id: b.id, sub: `${datetime(b.created)}${b.note ? ' · ' + b.note : ''}`, password: '', error: '', tried: false }) }
async function doDownload() {
  dl.tried = true
  if (pwBad(dl.password)) return
  dl.busy = true
  dl.error = ''
  try { await download(`/backups/${dl.id}/download`, { password: dl.password }); dl.open = false } catch (e) { dl.error = errText(e) } finally { dl.busy = false }
}
function openUpload() { Object.assign(ul, { open: true, file: null, password: '', error: '', tried: false }) }
async function doUpload() {
  ul.tried = true
  if (!ul.file || pwBad(ul.password)) return
  ul.busy = true
  ul.error = ''
  const form = new FormData()
  form.append('password', ul.password)
  form.append('file', ul.file)
  try {
    const r = await upload('/backups/upload', form)
    ul.open = false
    toast(r.warnings?.length ? t('backup.uploaded_warn') : t('backup.uploaded'))
    loadBackups()
  } catch (e) { ul.error = errText(e) } finally { ul.busy = false }
}
function restoreMessage(b) {
  const w = (b.warnings || []).map((x) => t('backup.warn_' + x + '_long')).join(' ')
  return t('backup.restore_confirm', { time: datetime(b.created) }) + (w ? ' ' + w : '')
}
async function restore(b) {
  try { await post(`/backups/${b.id}/restore`); waitReboot() } catch (e) { toastError(e) }
}
async function removeBackups(ids) {
  await post('/backups/delete', { ids })
  if (be.row && ids.includes(be.row.id)) be.open = false
  loadBackups()
}
async function factoryReset() {
  try { await post('/system/factory-reset'); waitReboot() } catch (e) { toastError(e) }
}

// 一键升级：从顶栏进来带 ?install=1 时，读到新版本后弹出确认；去掉参数，刷新页面不会再弹
const route = useRoute()
const router = useRouter()
async function maybeQuick() {
  if (!route.query.install) return
  router.replace({ query: {} })
  await load()
  if (st.value.latest && canInstall.value) askInstall('online', st.value.latest.version)
}
// 已经在本页时点顶栏的“立即升级”：路由只变了参数，组件不会重新挂载，靠监听参数
watch(() => route.query.install, (v) => { if (v) maybeQuick() })
onMounted(async () => {
  loadBackups()
  loadAuto()
  loadTasks()
  get('/system/info').then((v) => { info.value = v || {} }).catch(() => {})
  if (route.query.install) maybeQuick()
  else load()
})
// 升级任务进行中每 2 秒刷新进度（统一轮询，页面隐藏时暂停）
timer = usePoll(() => (st.value.job.running || st.value.pending ? load() : null), 2000, { immediate: false })
</script>

<style scoped>
.up-gap { margin-bottom: var(--sp-4); }
.up-gap2 { margin-top: 12px; }
.up-notes { margin: 0; padding-left: 18px; color: var(--text-2); line-height: 1.8; }
.up-pre { white-space: pre-line; line-height: 1.7; }
.up-ops { display: flex; flex-wrap: wrap; gap: 8px; }
.up-src { overflow-wrap: anywhere; }
.up-macs { overflow-wrap: anywhere; white-space: pre-wrap; }
.up-prog { margin-top: 16px; display: flex; flex-direction: column; gap: 6px; }
.up-prog-t { display: flex; justify-content: space-between; gap: 12px; font-size: var(--fs-13); }
.up-list { margin: 0 0 16px; padding-left: 18px; color: var(--text-2); line-height: 1.9; }
.up-staged { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 16px; }
.up-win { display: flex; align-items: center; gap: 8px; }
.up-time { width: 110px; }
.up-dt { max-width: 240px; }
.up-pad { padding: 0 18px 14px; }
.up-reboot { display: flex; align-items: center; gap: 8px; margin: 0; }
</style>
